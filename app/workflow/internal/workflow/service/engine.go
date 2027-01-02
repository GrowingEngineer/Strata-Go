package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// maxFlowSteps 限制单次推进的最大节点数，用于发现定义中的环。 | maxFlowSteps limits the maximum number of nodes advanced in a single step, used to detect cycles in the definition.
const maxFlowSteps = 200

// StartInstInput 是发起流程的入参。 | StartInstInput is the input parameter for starting a process.
type StartInstInput struct {
	ProcKey     string                     `json:"proc_key"`
	BizType     string                     `json:"biz_type"`
	BusinessKey string                     `json:"business_key"`
	BizTitle    string                     `json:"biz_title"`
	FormData    json.RawMessage            `json:"form_data,omitempty"`
	Vars        map[string]json.RawMessage `json:"vars,omitempty"`
}

// assignee 是解析后的审批人。 | Assignee is the parsed approver.
type assignee struct {
	UserID int64
	OrgID  int64
}

// flowGraph 是流程定义的运行期图结构：节点索引 + 出边索引。 | flowGraph is the runtime graph structure defined by the process: node index + outbound index.
type flowGraph struct {
	nodes    []model.ProcessNode
	byKey    map[string]*model.ProcessNode
	outEdges map[string][]model.ProcessEdge
	startKey string
	endKey   string
}

// loadGraph 加载定义的全部节点与连线，并定位开始/结束节点。 | loadGraph loads all nodes and connections of a definition and locates the start/end nodes.
func (s *Service) loadGraph(ctx context.Context, q dbx.Querier, defID int64) (*flowGraph, error) {
	nodes, err := s.repo.ListNodesByDefID(ctx, q, defID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process nodes")
	}
	edges, err := s.repo.ListEdgesByDefID(ctx, q, defID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process edges")
	}

	g := &flowGraph{
		nodes:    nodes,
		byKey:    make(map[string]*model.ProcessNode, len(nodes)),
		outEdges: make(map[string][]model.ProcessEdge, len(nodes)),
	}
	for i := range nodes {
		node := &nodes[i]
		g.byKey[node.NodeKey] = node
		if node.NodeType == model.NodeTypeStart && g.startKey == "" {
			g.startKey = node.NodeKey
		}
		if node.NodeType == model.NodeTypeEnd && g.endKey == "" {
			g.endKey = node.NodeKey
		}
	}
	for _, edge := range edges {
		g.outEdges[edge.SourceKey] = append(g.outEdges[edge.SourceKey], edge)
	}
	for key := range g.outEdges {
		items := g.outEdges[key]
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Priority != items[j].Priority {
				return items[i].Priority < items[j].Priority
			}
			return items[i].ID < items[j].ID
		})
		g.outEdges[key] = items
	}
	if len(nodes) == 0 {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "process definition is missing nodes")
	}
	return g, nil
}

// hasApprovalNode 判断定义中是否存在审批节点。 | hasApprovalNode determines if there is an approval node in the definition.
func (g *flowGraph) hasApprovalNode() bool {
	for i := range g.nodes {
		if g.nodes[i].IsApproval() {
			return true
		}
	}
	return false
}

// next 依据出边计算下一节点：按 priority 升序逐条求值，条件为真即命中； | next: calculate the next node based on the outward edge: evaluate each node in ascending order of priority; if true, it is a hit;
// 条件为空视为默认分支；求值失败直接返回错误，绝不静默走默认分支。 | If the condition is null, it is considered the default branch; If evaluation fails, it returns an error directly; it will never silently follow the default branch.
func (s *Service) next(ctx context.Context, g *flowGraph, fromKey string, env map[string]any) (string, error) {
	// 为尚未产出结果的 AI 节点变量补齐零值默认，避免 fail_open 后条件访问缺失字段失败。 | Fill zero-value defaults for AI node variables without results to avoid missing-field condition failures after fail_open.
	applyAIDefaults(g, env)
	edges := g.outEdges[fromKey]
	if len(edges) == 0 {
		return "", nil
	}
	var defaultKey string
	for i := range edges {
		edge := &edges[i]
		expr := ""
		if edge.ConditionExpr != nil {
			expr = strings.TrimSpace(*edge.ConditionExpr)
		}
		if expr == "" {
			if defaultKey == "" {
				defaultKey = edge.TargetKey
			}
			continue
		}
		matched, err := EvalCondition(ctx, expr, env)
		if err != nil {
			return "", errcode.Newf(errcode.CodeFailedPrecondition,
				"failed to evaluate condition branch of node %s (expression %q): %v", fromKey, expr, err)
		}
		if matched {
			if _, ok := g.byKey[edge.TargetKey]; !ok {
				return "", errcode.Newf(errcode.CodeFailedPrecondition,
					"condition branch target node %s does not exist", edge.TargetKey)
			}
			return edge.TargetKey, nil
		}
	}
	if defaultKey == "" {
		return "", nil
	}
	if _, ok := g.byKey[defaultKey]; !ok {
		return "", errcode.Newf(errcode.CodeFailedPrecondition, "default branch target node %s does not exist", defaultKey)
	}
	return defaultKey, nil
}

// previousApprovalKey 返回 nodeKey 上游最近的审批节点，用于驳回回退。 | previousApprovalKey returns the nearest upstream approval node of nodeKey, used for rollback.
// 自动节点（AI、条件、抄送、开始等）不参与人工处理，回溯时直接跳过， | Automatic nodes (AI, condition, CC, start, etc.) have no human handling and are skipped while walking back,
// 以便在审批节点之间插入 AI 节点后驳回仍回退到上一审批节点。 | so inserting an AI node between approval nodes keeps rejection rolling back to the previous approval node.
func (g *flowGraph) previousApprovalKey(nodeKey string) string {
	inEdges := make(map[string][]string, len(g.nodes))
	for i := range g.nodes {
		sourceKey := g.nodes[i].NodeKey
		for j := range g.outEdges[sourceKey] {
			target := g.outEdges[sourceKey][j].TargetKey
			inEdges[target] = append(inEdges[target], sourceKey)
		}
	}
	visited := map[string]bool{nodeKey: true}
	queue := []string{nodeKey}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, sourceKey := range inEdges[current] {
			if visited[sourceKey] {
				continue
			}
			visited[sourceKey] = true
			if node, ok := g.byKey[sourceKey]; ok && node.IsApproval() {
				return sourceKey
			}
			queue = append(queue, sourceKey)
		}
	}
	return ""
}

// buildEnv 组装条件表达式求值环境：内置变量 + 表单数据字段 + wf_process_var。 | buildEnv assembles the evaluation environment for conditional expressions: built-in variables + form data fields + wf_process_var.
func buildEnv(inst *model.ProcessInst, vars map[string]json.RawMessage) map[string]any {
	env := map[string]any{
		"initiator_id": inst.InitiatorID,
		"org_id":       inst.OrgID,
		"tenant_id":    inst.TenantID,
		"proc_key":     inst.ProcKey,
		"biz_type":     inst.BizType,
		"business_key": inst.BusinessKey,
	}
	// 表单数据先入环境，wf_process_var 后入，便于用变量覆盖/补录字段。 | Form data is entered first into the environment, wf_process_var later, making it easy to overwrite or fill fields with variables.
	if form := decodeObject(inst.FormData); form != nil {
		for key, value := range form {
			env[key] = value
		}
	}
	for key, raw := range vars {
		env[key] = decodeAny(raw)
	}
	return env
}

// applyAIDefaults 为图中所有 AI 节点的结果变量预置零值默认（仅在环境里尚不存在该变量时）， | applyAIDefaults pre-populates zero-value defaults for all AI node result variables in the graph (only when the variable is not yet present in the environment),
// 使 fail_open 或尚未产出结果时条件表达式访问 ai_risk.level 等字段不会因缺少键而报错。 | so condition expressions accessing fields like ai_risk.level do not fail on missing keys after fail_open or before results exist.
func applyAIDefaults(g *flowGraph, env map[string]any) {
	if g == nil || env == nil {
		return
	}
	for i := range g.nodes {
		node := &g.nodes[i]
		if node.NodeType != model.NodeTypeAI {
			continue
		}
		cfg, err := parseAIConfig(node.AIConfig)
		if err != nil {
			continue
		}
		key := cfg.EffectiveResultVar(node.NodeKey)
		if _, exists := env[key]; exists {
			continue
		}
		def := schemaDefault(cfg.OutputSchema)
		if def == nil {
			def = map[string]any{}
		}
		env[key] = def
	}
}

// decodeObject 把 JSON 对象解析为 map，非对象返回 nil。 | decodeObject parses JSON objects as maps, and returns nil as non-objects.
func decodeObject(raw json.RawMessage) map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	// 表单数值统一转成 int64/float64，避免 expr 中 json.Number 与字面量比较报类型不匹配。 | Form numeric values are uniformly converted to int64/float64 to avoid type mismatches when json.Number is compared with literals in expr.
	for key, item := range value {
		value[key] = normalizeValue(item)
	}
	return value
}

// normalizeValue 把 json.Number 递归转换为 int64 或 float64。 | normalizeValue recursively converts json.Number to int64 or float64.
func normalizeValue(value any) any {
	switch v := value.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		if f, err := v.Float64(); err == nil {
			return f
		}
		return v.String()
	case map[string]any:
		for key, item := range v {
			v[key] = normalizeValue(item)
		}
		return v
	case []any:
		for i := range v {
			v[i] = normalizeValue(v[i])
		}
		return v
	default:
		return value
	}
}

// decodeAny 把任意 JSON 值解析为 Go 值，数值保留 json.Number。 | decodeAny parses any JSON value into a Go value, keeping the value in json. Number。
func decodeAny(raw json.RawMessage) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return string(trimmed)
	}
	return normalizeValue(value)
}

// StartInstance 发起流程实例：按连线图推进，遇到审批节点生成待办。 | StartInstance: Initiate process example: proceed according to the wiring diagram, generate a to-do when encountering approval nodes.
func (s *Service) StartInstance(ctx context.Context, claims *authx.Claims, in StartInstInput) (*InstanceDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	procKey := strings.TrimSpace(in.ProcKey)
	if procKey == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "proc_key cannot be empty")
	}
	bizType := strings.TrimSpace(in.BizType)
	if bizType == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "biz_type cannot be empty")
	}
	businessKey := strings.TrimSpace(in.BusinessKey)
	if businessKey == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "business_key cannot be empty")
	}

	tenantID := claims.CompanyID
	def, err := s.repo.GetPublishedDef(ctx, nil, tenantID, procKey)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.Newf(errcode.CodeFailedPrecondition, "process %s has no published version", procKey)
		}
		return nil, translateRepoErr(err, "failed to query process definitions")
	}

	schema, _, err := s.resolveFormSchema(ctx, nil, tenantID, def.FormCode)
	if err != nil {
		return nil, err
	}
	if err := ValidateFormData(schema, in.FormData); err != nil {
		return nil, err
	}

	orgPath := claims.OrgPath
	inst := &model.ProcessInst{
		TenantID:         tenantID,
		OrgID:            claims.OrgID,
		OrgPath:          orgPath,
		ProcKey:          def.ProcKey,
		DefID:            def.ID,
		DefVersion:       def.Version,
		BizType:          bizType,
		BusinessKey:      businessKey,
		BizTitle:         optionalString(in.BizTitle),
		InitiatorID:      claims.UserID,
		InitiatorOrgPath: optionalString(orgPath),
		Status:           model.InstStatusRunning,
		FormData:         in.FormData,
	}
	if err := s.launch(ctx, claims, inst, in.Vars); err != nil {
		return nil, err
	}
	return s.GetInstance(ctx, claims, inst.ID)
}

// launch 在事务内创建实例、写发起记录、落变量并从开始节点推进。 | launch creates an instance, writes an initiation record, applies variables, and advances from the start node within a transaction.
func (s *Service) launch(ctx context.Context, claims *authx.Claims, inst *model.ProcessInst,
	vars map[string]json.RawMessage) error {
	g, err := s.loadGraph(ctx, nil, inst.DefID)
	if err != nil {
		return err
	}
	if !g.hasApprovalNode() {
		return errcode.New(errcode.CodeFailedPrecondition, "process definition is missing an approval node")
	}

	err = s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		if err := s.repo.CreateInst(ctx, tx, inst); err != nil {
			return err
		}
		action := model.ActionStart
		opinion := "发起流程"
		if inst.OriginInstID != nil {
			action = model.ActionResubmit
			opinion = fmt.Sprintf("驳回后重新提交（来源实例 %d）", *inst.OriginInstID)
		}
		if err := s.writeRecord(ctx, tx, inst, "", "", nil, claims.UserID, action, opinion, nil); err != nil {
			return err
		}
		mergedVars := mergeVars(inst.FormData, vars)
		if err := s.repo.SaveVars(ctx, tx, inst.ID, mergedVars); err != nil {
			return err
		}
		return s.advanceFrom(ctx, tx, inst, g, g.startKey, mergedVars)
	})
	if err != nil {
		return translateRepoErr(err, "failed to start process")
	}
	return nil
}

// mergeVars 合并表单字段与调用方显式变量，形成 wf_process_var 的写入内容。 | mergeVars merges form fields with explicit caller variables to form the content written to wf_process_var.
func mergeVars(formData json.RawMessage, vars map[string]json.RawMessage) map[string]json.RawMessage {
	merged := make(map[string]json.RawMessage)
	if form := decodeObject(formData); form != nil {
		for key, value := range form {
			raw, err := json.Marshal(value)
			if err != nil {
				continue
			}
			merged[key] = raw
		}
	}
	for key, value := range vars {
		if strings.TrimSpace(key) == "" {
			continue
		}
		merged[key] = value
	}
	return merged
}

// advanceFrom 从指定节点开始推进流程，直到生成待办或流程进入终态。 | advanceFrom Advances the process from the specified node until a to-do is generated or the process enters its final state.
func (s *Service) advanceFrom(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	g *flowGraph, fromKey string, vars map[string]json.RawMessage) error {
	env := buildEnv(inst, vars)
	key := fromKey
	for step := 0; ; step++ {
		if step > maxFlowSteps {
			return errcode.New(errcode.CodeFailedPrecondition, "process exceeded the maximum number of transitions; check the process definition for cycles")
		}
		if key == "" {
			return s.finishInst(ctx, q, inst, g, model.InstStatusApproved)
		}
		node, ok := g.byKey[key]
		if !ok {
			return errcode.Newf(errcode.CodeFailedPrecondition, "node %s is not defined in the process definition", key)
		}

		switch node.NodeType {
		case model.NodeTypeApproval:
			return s.enterApprovalNode(ctx, q, inst, node)
		case model.NodeTypeCC:
			if err := s.enterCCNode(ctx, q, inst, node); err != nil {
				return err
			}
		case model.NodeTypeEnd:
			return s.finishInst(ctx, q, inst, g, model.InstStatusApproved)
		case model.NodeTypeAI:
			// AI 节点创建任务并写 outbox 事件，等待 ai 服务回调后推进，不在本事务内自动通过。 | AI node creates a task and writes the outbox event; progression waits for the ai service callback and is not auto-passed in this transaction.
			_, err := s.enterAINode(ctx, q, inst, node)
			return err
		case model.NodeTypeStart, model.NodeTypeCondition, model.NodeTypeParallel, model.NodeTypeService:
			opinion := "自动通过：" + node.NodeType
			if node.NodeType == model.NodeTypeService && node.ServiceTopic != nil {
				opinion = "服务节点，事件 topic：" + *node.ServiceTopic
			}
			if err := s.writeRecord(ctx, q, inst, node.NodeKey, node.NodeName, nil,
				inst.InitiatorID, model.ActionAutoPass, opinion, nil); err != nil {
				return err
			}
		default:
			return errcode.Newf(errcode.CodeFailedPrecondition, "unsupported node type %s", node.NodeType)
		}

		nextKey, err := s.next(ctx, g, key, env)
		if err != nil {
			return err
		}
		key = nextKey
	}
}

// enterApprovalNode 进入审批节点：解析审批人并生成 PENDING 待办。 | enterApprovalNode enters the approval node: parses approvers and generates PENDING to-dos.
func (s *Service) enterApprovalNode(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	node *model.ProcessNode) error {
	assignees, err := s.resolveAssignees(ctx, q, inst.TenantID, node, inst.InitiatorID)
	if err != nil {
		return err
	}
	if len(assignees) == 0 {
		return errcode.Newf(errcode.CodeFailedPrecondition, "no assignee resolved for node %s", node.NodeKey)
	}

	multiMode := model.MultiModeAny
	if node.MultiMode != nil && *node.MultiMode != "" {
		multiMode = *node.MultiMode
	}
	var deadline *time.Time
	if node.TimeoutHours != nil && *node.TimeoutHours > 0 {
		d := time.Now().Add(time.Duration(*node.TimeoutHours) * time.Hour)
		deadline = &d
	}
	for _, a := range assignees {
		task := &model.ProcessTask{
			TenantID:      inst.TenantID,
			InstID:        inst.ID,
			NodeKey:       node.NodeKey,
			NodeName:      node.NodeName,
			AssigneeID:    a.UserID,
			AssigneeOrgID: argOrg(a.OrgID),
			Status:        model.TaskStatusPending,
			MultiMode:     optionalString(multiMode),
			Deadline:      deadline,
		}
		if err := s.repo.CreateTask(ctx, q, task); err != nil {
			return err
		}
		// 待办创建成功后，同一事务内为每个审批人写一条待办事件， | After a task is successfully created, a to-do event is written for each approver within the same transaction.
		// 供 notify 落站内消息，保证「有待办就有提醒」。 | Used by notify to send in-site messages, ensuring "if there is a pending task, there is a notification."
		if err := s.emitTaskCreatedEvent(ctx, q, inst, node.NodeKey, node.NodeName, task); err != nil {
			return err
		}
	}

	nodeKey := node.NodeKey
	inst.CurrentNodeKey = &nodeKey
	if inst.Status == "" {
		inst.Status = model.InstStatusRunning
	}
	return s.repo.UpdateInstProgress(ctx, q, inst)
}

// enterCCNode 进入抄送节点：解析抄送人并写入 wf_process_cc。 | enterCCNode enters the CC node: parses the CC and writes to the wf_process_cc.
func (s *Service) enterCCNode(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	node *model.ProcessNode) error {
	assignees, err := s.resolveAssignees(ctx, q, inst.TenantID, node, inst.InitiatorID)
	if err != nil {
		return err
	}
	userIDs := make([]int64, 0, len(assignees))
	for _, a := range assignees {
		userIDs = append(userIDs, a.UserID)
	}
	if err := s.repo.CreateCCs(ctx, q, inst.TenantID, inst.ID, userIDs); err != nil {
		return translateRepoErr(err, "failed to write CC record")
	}
	opinion := fmt.Sprintf("抄送 %d 人", len(userIDs))
	return s.writeRecord(ctx, q, inst, node.NodeKey, node.NodeName, nil,
		inst.InitiatorID, model.ActionCC, opinion, nil)
}

// finishInst 把实例置为终态，写结束记录并投递终态事件到 sys_outbox。 | finishInst sets the instance to the final state, writes the end record, and delivers the final state event to the sys_outbox.
func (s *Service) finishInst(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	g *flowGraph, status string) error {
	now := time.Now()
	inst.Status = status
	inst.EndTime = &now
	inst.CurrentNodeKey = nil
	if err := s.repo.UpdateInstProgress(ctx, q, inst); err != nil {
		return err
	}

	nodeKey, nodeName := "", "流程结束"
	if g != nil && g.endKey != "" {
		if endNode, ok := g.byKey[g.endKey]; ok {
			nodeKey = endNode.NodeKey
			nodeName = endNode.NodeName
		}
	}
	if err := s.writeRecord(ctx, q, inst, nodeKey, nodeName, nil,
		inst.InitiatorID, model.ActionEnd, "流程结束："+status, nil); err != nil {
		return err
	}
	return s.emitFinishedEvent(ctx, q, inst, now)
}

// emitFinishedEvent 在业务事务内写入 sys_outbox，event_id 幂等保证重复不再插入。 | emitFinishedEvent writes to sys_outbox within the business transaction; event_id idempotency ensures duplicate insertions are prevented.
func (s *Service) emitFinishedEvent(ctx context.Context, q dbx.Querier, inst *model.ProcessInst, endTime time.Time) error {
	payload, err := json.Marshal(map[string]any{
		"bizId":             inst.BusinessKey,
		"processInstanceId": inst.ID,
		"result":            inst.Status,
		"endTime":           endTime.Format(time.RFC3339),
		"procKey":           inst.ProcKey,
		"bizType":           inst.BizType,
		"tenantId":          inst.TenantID,
	})
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to serialize terminal event: %v", err)
	}
	rec := repo.OutboxRecord{
		EventID:   fmt.Sprintf("wf-finished-%d", inst.ID),
		Topic:     model.TopicProcessFinished,
		EventType: model.EventTypeProcessFinished,
		Payload:   payload,
	}
	return translateRepoErr(s.repo.InsertOutbox(ctx, q, inst.TenantID, rec), "failed to write terminal event")
}

// emitTaskCreatedEvent 在业务事务内写入待办创建事件（每个审批人一条）， | emitTaskCreatedEvent writes a task creation event within a business transaction (one per approver).
// event_id 由 taskID + assigneeID 唯一确定，重复写入由唯一约束幂等忽略。 | event_id Uniquely determined by taskID + assigneeID, repeated writes are ignored by unique constraint idempotents.
func (s *Service) emitTaskCreatedEvent(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	nodeKey, nodeName string, task *model.ProcessTask) error {
	// 流程名称优先取定义名，取不到时回退 procKey，事件不因名称缺失而丢失。 | Process names are prioritized by definition; if not found, procKey is rolled back, and events are not lost due to missing names.
	procName := inst.ProcKey
	if inst.DefID > 0 {
		if def, err := s.repo.GetDefByID(ctx, q, inst.TenantID, inst.DefID); err == nil && def != nil && def.Name != "" {
			procName = def.Name
		}
	}
	bizTitle := ""
	if inst.BizTitle != nil {
		bizTitle = strings.TrimSpace(*inst.BizTitle)
	}
	createTime := task.CreateTime
	if createTime.IsZero() {
		createTime = time.Now()
	}
	payload, err := json.Marshal(map[string]any{
		"tenantId":          inst.TenantID,
		"processInstanceId": inst.ID,
		"procKey":           inst.ProcKey,
		"processName":       procName,
		"taskId":            task.ID,
		"nodeKey":           nodeKey,
		"nodeName":          nodeName,
		"assigneeId":        task.AssigneeID,
		"bizType":           inst.BizType,
		"bizId":             inst.BusinessKey,
		"bizTitle":          bizTitle,
		"initiatorId":       inst.InitiatorID,
		"createTime":        createTime.Format(time.RFC3339),
	})
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to serialize to-do event: %v", err)
	}
	rec := repo.OutboxRecord{
		EventID:   fmt.Sprintf("wf-task-created-%d-%d", task.ID, task.AssigneeID),
		Topic:     model.TopicTaskCreated,
		EventType: model.EventTypeTaskCreated,
		Payload:   payload,
	}
	return translateRepoErr(s.repo.InsertOutbox(ctx, q, inst.TenantID, rec), "failed to write to-do event")
}

// writeRecord 写入一条审批记录。 | writeRecord writes an approval record.
func (s *Service) writeRecord(ctx context.Context, q dbx.Querier, inst *model.ProcessInst,
	nodeKey, nodeName string, taskID *int64, operatorID int64, action, opinion string,
	attachments json.RawMessage) error {
	record := &model.ProcessRecord{
		TenantID:    inst.TenantID,
		InstID:      inst.ID,
		NodeKey:     nodeKey,
		NodeName:    nodeName,
		TaskID:      taskID,
		OperatorID:  &operatorID,
		Action:      action,
		Opinion:     optionalString(opinion),
		Attachments: attachments,
	}
	return s.repo.CreateRecord(ctx, q, record)
}

// resolveAssignees 按 assignee_type / assignee_value 解析审批人或抄送人。 | resolveAssignees resolves approvers or CC recipients based on assignee_type / assignee_value.
func (s *Service) resolveAssignees(ctx context.Context, q dbx.Querier, tenantID int64,
	node *model.ProcessNode, initiatorID int64) ([]assignee, error) {
	assigneeType := ""
	if node.AssigneeType != nil {
		assigneeType = strings.ToUpper(strings.TrimSpace(*node.AssigneeType))
	}
	spec, err := parseAssigneeValue(node.AssigneeValue)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "invalid assignee_value for node %s: %v", node.NodeKey, err)
	}

	result := make([]assignee, 0, len(spec.UserIDs)+len(spec.OrgIDs))
	seen := make(map[int64]struct{}, 8)
	push := func(userID, orgID int64) {
		if userID <= 0 {
			return
		}
		if _, ok := seen[userID]; ok {
			return
		}
		seen[userID] = struct{}{}
		result = append(result, assignee{UserID: userID, OrgID: orgID})
	}

	switch assigneeType {
	case "USER", "USER_LIST":
		for _, id := range spec.UserIDs {
			push(id, 0)
		}
	case "ORG":
		for _, orgID := range spec.OrgIDs {
			users, err := s.repo.ListUserIDsByOrg(ctx, q, tenantID, orgID)
			if err != nil {
				return nil, translateRepoErr(err, "failed to query organization members")
			}
			for _, uid := range users {
				push(uid, orgID)
			}
		}
	case "ROLE":
		role := spec.Role
		if role == "" && len(spec.UserIDs) == 1 {
			role = strconv.FormatInt(spec.UserIDs[0], 10)
		}
		if role == "" {
			return nil, errcode.Newf(errcode.CodeInvalidArgument, "node %s has no roles configured", node.NodeKey)
		}
		users, err := s.repo.ListUserIDsByRole(ctx, q, tenantID, role)
		if err != nil {
			return nil, translateRepoErr(err, "failed to query role members")
		}
		for _, uid := range users {
			push(uid, 0)
		}
	case "INITIATOR":
		push(initiatorID, 0)
	default:
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "node %s: assignee type %q is not supported yet", node.NodeKey, assigneeType)
	}
	return result, nil
}

// assigneeSpec 是 assignee_value 的解析结果，兼容数字、字符串、数组与对象四种写法。 | assigneeSpec is the parsing result of assignee_value, compatible with four formats: numbers, strings, arrays, and objects.
type assigneeSpec struct {
	UserIDs []int64
	OrgIDs  []int64
	Role    string
}

// parseAssigneeValue 解析节点指派值。 | parseAssigneeValue parses the node's assigned value.
func parseAssigneeValue(raw json.RawMessage) (assigneeSpec, error) {
	var spec assigneeSpec
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return spec, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return spec, err
	}

	switch v := value.(type) {
	case json.Number:
		id, err := v.Int64()
		if err != nil {
			return spec, err
		}
		spec.UserIDs = append(spec.UserIDs, id)
	case string:
		appendScalar(&spec, v)
	case []any:
		for _, item := range v {
			switch item := item.(type) {
			case json.Number:
				id, err := item.Int64()
				if err != nil {
					return spec, err
				}
				spec.UserIDs = append(spec.UserIDs, id)
			case string:
				appendScalar(&spec, item)
			default:
				return spec, errcode.New(errcode.CodeInvalidArgument, "array elements must be numbers or strings")
			}
		}
	case map[string]any:
		if err := applyMapSpec(&spec, v); err != nil {
			return spec, err
		}
	default:
		return spec, errcode.New(errcode.CodeInvalidArgument, "unsupported type")
	}
	return spec, nil
}

// appendScalar 把单个字符串按数字 ID 或角色编码归类。 | appendScalar classifies a single string by numeric ID or role code.
func appendScalar(spec *assigneeSpec, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	if id, err := strconv.ParseInt(value, 10, 64); err == nil {
		spec.UserIDs = append(spec.UserIDs, id)
		return
	}
	if spec.Role == "" {
		spec.Role = value
	}
}

// applyMapSpec 解析对象形式的指派值。 | applyMapSpec parses assignment values in object form.
func applyMapSpec(spec *assigneeSpec, value map[string]any) error {
	for key, item := range value {
		switch strings.ToLower(key) {
		case "user_id", "user_ids", "users", "user":
			if err := appendIDs(item, &spec.UserIDs); err != nil {
				return err
			}
		case "org_id", "org_ids", "orgs", "org":
			if err := appendIDs(item, &spec.OrgIDs); err != nil {
				return err
			}
		case "role", "role_code", "roles":
			switch role := item.(type) {
			case string:
				spec.Role = strings.TrimSpace(role)
			case []any:
				if len(role) > 0 {
					if s, ok := role[0].(string); ok {
						spec.Role = strings.TrimSpace(s)
					}
				}
			}
		}
	}
	return nil
}

// appendIDs 把数字/字符串/数组形式的 ID 追加到目标集合。 | appendIDs append IDs in the form of numbers/strings/arrays to the target collection.
func appendIDs(item any, target *[]int64) error {
	switch v := item.(type) {
	case json.Number:
		id, err := v.Int64()
		if err != nil {
			return err
		}
		*target = append(*target, id)
	case string:
		id, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return err
		}
		*target = append(*target, id)
	case []any:
		for _, sub := range v {
			if err := appendIDs(sub, target); err != nil {
				return err
			}
		}
	default:
		return errcode.New(errcode.CodeInvalidArgument, "ID must be a number or string")
	}
	return nil
}

// argOrg 把可选组织 ID 转为写入参数。 | argOrg converts the optional organization ID into a write parameter.
func argOrg(orgID int64) *int64 {
	if orgID <= 0 {
		return nil
	}
	return &orgID
}
