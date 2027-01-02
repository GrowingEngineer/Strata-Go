package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// NodeInput 是创建流程定义时的节点入参。 | NodeInput is the node input parameter when creating the process definition.
type NodeInput struct {
	NodeKey       string          `json:"node_key"`
	NodeName      string          `json:"node_name"`
	NodeType      string          `json:"node_type"`
	MultiMode     string          `json:"multi_mode,omitempty"`
	AssigneeType  string          `json:"assignee_type,omitempty"`
	AssigneeValue json.RawMessage `json:"assignee_value,omitempty"`
	TimeoutHours  *int            `json:"timeout_hours,omitempty"`
	TimeoutAction string          `json:"timeout_action,omitempty"`
	ServiceTopic  string          `json:"service_topic,omitempty"`
	AllowReject   *int8           `json:"allow_reject,omitempty"`
	SortNo        int             `json:"sort_no"`
	// PositionX / PositionY 是画布坐标，仅用于可视化设计器还原布局。 | PositionX / PositionY are canvas coordinates, used only for the visual designer to restore layouts.
	// 坐标 0 是合法值（画布原点），因此不加 omitempty，避免 0 值被省略后 | Coordinate 0 is a valid value (canvas origin), so omitempty is not added to prevent the 0 value from being omitted.
	// 前端无法区分「坐标就是 0」与「没有坐标」。 | The front end cannot distinguish between "coordinate is 0" and "no coordinate".
	PositionX int `json:"position_x"`
	PositionY int `json:"position_y"`
	// AIConfig 是 AI 节点配置，仅 node_type=AI 时允许且必须提供。 | AIConfig is the AI node config, allowed and required only when node_type=AI.
	AIConfig json.RawMessage `json:"ai_config,omitempty"`
}

// EdgeInput 是创建流程定义时的连线入参。 | EdgeInput is a connected input parameter when creating a flow definition.
type EdgeInput struct {
	SourceKey     string `json:"source_key"`
	TargetKey     string `json:"target_key"`
	ConditionExpr string `json:"condition_expr,omitempty"`
	Priority      int    `json:"priority"`
}

// CreateDefInput 是创建流程定义的入参。 | CreateDefInput is the parameter used to create the process definition.
type CreateDefInput struct {
	ProcKey     string      `json:"proc_key"`
	Name        string      `json:"name"`
	FormCode    string      `json:"form_code,omitempty"`
	OwnerSystem string      `json:"owner_system,omitempty"`
	Remark      string      `json:"remark,omitempty"`
	Nodes       []NodeInput `json:"nodes"`
	Edges       []EdgeInput `json:"edges,omitempty"`
}

// DefDetail 是流程定义详情，含节点与连线。 | DefDetail contains process definition details, including nodes and connections.
type DefDetail struct {
	Def   *model.ProcessDef   `json:"def"`
	Nodes []model.ProcessNode `json:"nodes"`
	Edges []model.ProcessEdge `json:"edges"`
}

// DefListFilter 是流程定义列表筛选条件。 | DefListFilter are filter conditions for the process definition list.
type DefListFilter struct {
	ProcKey     string
	Status      string
	OwnerSystem string
}

// CreateDef 创建流程定义：同 proc_key 版本号自增，初始状态为草稿。 | CreateDef Creation Process Definition: Same as proc_key Version number increments, initial state is Draft.
func (s *Service) CreateDef(ctx context.Context, claims *authx.Claims, in CreateDefInput) (*DefDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	procKey := strings.TrimSpace(in.ProcKey)
	if procKey == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "proc_key cannot be empty")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "process name cannot be empty")
	}
	nodes, edges, err := buildDefinitionNodes(in.Nodes, in.Edges)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "process nodes cannot be empty")
	}
	if err := s.validateDef(ctx, nil, claims.CompanyID, optionalString(in.FormCode), nodes, edges); err != nil {
		return nil, err
	}

	tenantID := claims.CompanyID
	def := &model.ProcessDef{
		TenantID:    tenantID,
		ProcKey:     procKey,
		Name:        name,
		FormCode:    optionalString(in.FormCode),
		OwnerSystem: defaultString(in.OwnerSystem, "workflow"),
		Status:      model.DefStatusDraft,
		Remark:      optionalString(in.Remark),
	}

	err = s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		version, err := s.repo.NextDefVersion(ctx, tx, tenantID, procKey)
		if err != nil {
			return err
		}
		def.Version = version
		if err := s.repo.CreateDef(ctx, tx, def); err != nil {
			return err
		}
		for i := range nodes {
			nodes[i].TenantID = tenantID
			nodes[i].DefID = def.ID
			if err := s.repo.CreateNode(ctx, tx, &nodes[i]); err != nil {
				return err
			}
		}
		for i := range edges {
			edges[i].DefID = def.ID
			if err := s.repo.CreateEdge(ctx, tx, &edges[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, translateRepoErr(err, "failed to create process definition")
	}
	return s.GetDef(ctx, claims, def.ID)
}

// ListDefs 分页查询流程定义。 | ListDefs Paginate and query process definitions.
func (s *Service) ListDefs(ctx context.Context, claims *authx.Claims, in DefListFilter, page dbx.PageReq) (dbx.PageResp[model.ProcessDef], error) {
	if claims == nil {
		return dbx.PageResp[model.ProcessDef]{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	normalized := page.Normalize()
	items, total, err := s.repo.ListDefs(ctx, nil, repo.DefFilter{
		TenantID:    claims.CompanyID,
		ProcKey:     in.ProcKey,
		Status:      in.Status,
		OwnerSystem: in.OwnerSystem,
		Offset:      normalized.Offset(),
		Limit:       normalized.Limit(),
	})
	if err != nil {
		return dbx.PageResp[model.ProcessDef]{}, translateRepoErr(err, "failed to query process definitions")
	}
	return dbx.NewPageResp(items, total, normalized), nil
}

// GetDef 查询流程定义详情，含节点与连线。 | GetDef query process definition details, including nodes and connections.
func (s *Service) GetDef(ctx context.Context, claims *authx.Claims, id int64) (*DefDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	def, err := s.repo.GetDefByID(ctx, nil, claims.CompanyID, id)
	if err != nil {
		return nil, translateRepoErr(err, "process definition does not exist")
	}
	nodes, err := s.repo.ListNodesByDefID(ctx, nil, def.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process nodes")
	}
	edges, err := s.repo.ListEdgesByDefID(ctx, nil, def.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process edges")
	}
	return &DefDetail{Def: def, Nodes: nodes, Edges: edges}, nil
}

// PublishDef 发布流程定义：同 proc_key 旧版本自动停用。 | PublishDef publishes a process definition: old versions with the same proc_key are automatically deactivated.
func (s *Service) PublishDef(ctx context.Context, claims *authx.Claims, id int64) (*DefDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	tenantID := claims.CompanyID
	def, err := s.repo.GetDefByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, translateRepoErr(err, "process definition does not exist")
	}
	if def.Status == model.DefStatusPublished {
		return nil, errcode.New(errcode.CodeConflict, "process definition is already published")
	}
	nodes, err := s.repo.ListNodesByDefID(ctx, nil, def.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process nodes")
	}
	edges, err := s.repo.ListEdgesByDefID(ctx, nil, def.ID)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query process edges")
	}
	if err := s.validateDef(ctx, nil, tenantID, def.FormCode, nodes, edges); err != nil {
		return nil, err
	}
	err = s.repo.WithTx(ctx, func(ctx context.Context, tx dbx.Querier) error {
		if err := s.repo.OfflineOtherPublished(ctx, tx, tenantID, def.ProcKey, def.ID); err != nil {
			return err
		}
		affected, err := s.repo.UpdateDefStatus(ctx, tx, tenantID, def.ID, model.DefStatusPublished)
		if err != nil {
			return err
		}
		if affected == 0 {
			return repo.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, translateRepoErr(err, "failed to publish process definition")
	}
	return s.GetDef(ctx, claims, def.ID)
}

// OfflineDef 停用流程定义。 | OfflineDef deactivates a process definition.
func (s *Service) OfflineDef(ctx context.Context, claims *authx.Claims, id int64) (*DefDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	tenantID := claims.CompanyID
	def, err := s.repo.GetDefByID(ctx, nil, tenantID, id)
	if err != nil {
		return nil, translateRepoErr(err, "process definition does not exist")
	}
	if def.Status != model.DefStatusPublished {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "only published process definitions can be disabled")
	}
	if _, err := s.repo.UpdateDefStatus(ctx, nil, tenantID, def.ID, model.DefStatusOffline); err != nil {
		return nil, translateRepoErr(err, "failed to disable process definition")
	}
	return s.GetDef(ctx, claims, def.ID)
}

// buildDefinitionNodes 校验并归一化节点与连线入参。 | buildDefinitionNodes validate and normalize nodes and connections as parameters.
func buildDefinitionNodes(inputs []NodeInput, edgeInputs []EdgeInput) ([]model.ProcessNode, []model.ProcessEdge, error) {
	nodes := make([]model.ProcessNode, 0, len(inputs))
	edges := make([]model.ProcessEdge, 0, len(edgeInputs))
	seen := make(map[string]struct{}, len(inputs))

	for i, in := range inputs {
		nodeKey := strings.TrimSpace(in.NodeKey)
		if nodeKey == "" {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "node %d is missing node_key", i+1)
		}
		if _, ok := seen[nodeKey]; ok {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "node %s is defined more than once", nodeKey)
		}
		seen[nodeKey] = struct{}{}

		nodeType := strings.ToUpper(strings.TrimSpace(in.NodeType))
		if nodeType == "" {
			nodeType = model.NodeTypeApproval
		}
		nodeName := strings.TrimSpace(in.NodeName)
		if nodeName == "" {
			nodeName = nodeKey
		}
		sortNo := in.SortNo
		if sortNo <= 0 {
			sortNo = (i + 1) * 10
		}
		allowReject := int8(1)
		if in.AllowReject != nil {
			allowReject = *in.AllowReject
		}
		multiMode := strings.ToUpper(strings.TrimSpace(in.MultiMode))
		if nodeType == model.NodeTypeApproval && multiMode == "" {
			multiMode = model.MultiModeAny
		}
		assigneeType := strings.ToUpper(strings.TrimSpace(in.AssigneeType))
		if nodeType == model.NodeTypeApproval && assigneeType == "" {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "approval node %s must configure assignee_type", nodeKey)
		}
		if nodeType == model.NodeTypeApproval && len(in.AssigneeValue) == 0 {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "approval node %s must configure assignee_value", nodeKey)
		}
		var aiConfig json.RawMessage
		if nodeType == model.NodeTypeAI {
			trimmed := strings.TrimSpace(string(in.AIConfig))
			if trimmed == "" || trimmed == "null" {
				return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "AI node %s must configure ai_config", nodeKey)
			}
			aiConfig = in.AIConfig
		} else if len(strings.TrimSpace(string(in.AIConfig))) > 0 && strings.TrimSpace(string(in.AIConfig)) != "null" {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "non-AI node %s cannot configure ai_config", nodeKey)
		}

		nodes = append(nodes, model.ProcessNode{
			NodeKey:       nodeKey,
			NodeName:      nodeName,
			NodeType:      nodeType,
			MultiMode:     optionalString(multiMode),
			AssigneeType:  optionalString(assigneeType),
			AssigneeValue: in.AssigneeValue,
			TimeoutHours:  in.TimeoutHours,
			TimeoutAction: optionalString(strings.ToUpper(strings.TrimSpace(in.TimeoutAction))),
			ServiceTopic:  optionalString(strings.TrimSpace(in.ServiceTopic)),
			AllowReject:   allowReject,
			SortNo:        sortNo,
			PositionX:     in.PositionX,
			PositionY:     in.PositionY,
			AIConfig:      aiConfig,
		})
	}

	for i, in := range edgeInputs {
		source := strings.TrimSpace(in.SourceKey)
		target := strings.TrimSpace(in.TargetKey)
		if source == "" || target == "" {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "edge %d is missing source_key or target_key", i+1)
		}
		if _, ok := seen[source]; !ok {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "edge source %s is not defined", source)
		}
		if _, ok := seen[target]; !ok {
			return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "edge target %s is not defined", target)
		}
		edges = append(edges, model.ProcessEdge{
			SourceKey:     source,
			TargetKey:     target,
			ConditionExpr: optionalString(strings.TrimSpace(in.ConditionExpr)),
			Priority:      in.Priority,
		})
	}
	return nodes, edges, nil
}

// translateRepoErr 把仓储错误转换为对外错误码。 | translateRepoErr converts warehouse errors into external error codes.
func translateRepoErr(err error, message string) error {
	if err == nil {
		return nil
	}
	var coded *errcode.Error
	if errors.As(err, &coded) {
		return err
	}
	switch {
	case errors.Is(err, repo.ErrNotFound):
		return errcode.New(errcode.CodeNotFound, message)
	case errors.Is(err, repo.ErrDuplicate):
		return errcode.Newf(errcode.CodeConflict, "%s: data already exists", message)
	default:
		return errcode.Newf(errcode.CodeInternal, "%s: %v", message, err)
	}
}

// formFieldExists 判断表单 schema 是否声明了指定顶层字段。 | formFieldExists reports whether the form schema declares the given top-level field.
func formFieldExists(schema *FormSchema, name string) bool {
	if schema == nil {
		return false
	}
	_, ok := schema.Properties[name]
	return ok
}

// optionalString 把空字符串转为 nil，保持可空列语义。 | optionalString converts an empty string to nil, maintaining nullable column semantics.
func optionalString(v string) *string {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// defaultString 为空时返回默认值。 | defaultString returns a default value if empty.
func defaultString(v, def string) string {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return def
	}
	return trimmed
}

// validateDef 在创建与发布时校验流程定义：必须有开始/结束节点与审批节点， | validateDef verifies process definitions during creation and publishing: there must be start/end nodes and approval nodes,
// 绑定的表单 schema 必须合法，条件表达式必须通过白名单与语法校验，且同一节点只能有一条默认分支。 | The bound form schema must be valid, conditional expressions must pass whitelisting and syntax validation, and only one default branch can exist within the same node.
func (s *Service) validateDef(ctx context.Context, q dbx.Querier, tenantID int64, formCode *string,
	nodes []model.ProcessNode, edges []model.ProcessEdge) error {
	var hasStart, hasEnd, hasApproval bool
	keys := make(map[string]struct{}, len(nodes))
	aiResultVars := make(map[string]string)
	for i := range nodes {
		node := &nodes[i]
		keys[node.NodeKey] = struct{}{}
		switch node.NodeType {
		case model.NodeTypeStart:
			hasStart = true
		case model.NodeTypeEnd:
			hasEnd = true
		case model.NodeTypeApproval:
			hasApproval = true
		case model.NodeTypeAI:
			// 校验 ai_config 并登记结果变量，供后续 CONDITION 引用。 | Validate ai_config and register the result variable for later CONDITION references.
			cfg, err := validateAIConfig(node.NodeKey, node.AIConfig, s.opts.AIAllowedModels)
			if err != nil {
				return err
			}
			if _, dup := aiResultVars[cfg.ResultVar]; dup {
				return errcode.Newf(errcode.CodeInvalidArgument, "AI result variable %s is defined more than once", cfg.ResultVar)
			}
			aiResultVars[cfg.ResultVar] = node.NodeKey
		default:
			if len(strings.TrimSpace(string(node.AIConfig))) > 0 && strings.TrimSpace(string(node.AIConfig)) != "null" {
				return errcode.Newf(errcode.CodeInvalidArgument, "non-AI node %s cannot configure ai_config", node.NodeKey)
			}
		}
	}
	if !hasStart {
		return errcode.New(errcode.CodeInvalidArgument, "process definition is missing a start node (node_type=START)")
	}
	if !hasEnd {
		return errcode.New(errcode.CodeInvalidArgument, "process definition is missing an end node (node_type=END)")
	}
	if !hasApproval {
		return errcode.New(errcode.CodeInvalidArgument, "process definition is missing an approval node (node_type=APPROVAL)")
	}

	schema, _, err := s.resolveFormSchema(ctx, q, tenantID, formCode)
	if err != nil {
		return err
	}
	allowedVars := ConditionVars(schema)
	for varName, nodeKey := range aiResultVars {
		if _, builtin := builtinVars[varName]; builtin {
			return errcode.Newf(errcode.CodeInvalidArgument, "Result variable %s of AI node %s conflicts with a built-in variable", nodeKey, varName)
		}
		if formFieldExists(schema, varName) {
			return errcode.Newf(errcode.CodeInvalidArgument, "Result variable %s of AI node %s conflicts with a form field", nodeKey, varName)
		}
		allowedVars[varName] = struct{}{}
	}

	defaults := make(map[string]int, len(nodes))
	for i := range edges {
		edge := &edges[i]
		if _, ok := keys[edge.SourceKey]; !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "edge source %s is not defined", edge.SourceKey)
		}
		if _, ok := keys[edge.TargetKey]; !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "edge target %s is not defined", edge.TargetKey)
		}
		expr := ""
		if edge.ConditionExpr != nil {
			expr = strings.TrimSpace(*edge.ConditionExpr)
		}
		if expr == "" {
			defaults[edge.SourceKey]++
			if defaults[edge.SourceKey] > 1 {
				return errcode.Newf(errcode.CodeInvalidArgument, "node %s has multiple default branches (unconditional edges); at most one is allowed", edge.SourceKey)
			}
			continue
		}
		if err := ValidateCondition(expr, allowedVars); err != nil {
			return err
		}
	}
	return nil
}
