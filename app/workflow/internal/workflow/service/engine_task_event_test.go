package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"platform/app/workflow/internal/workflow/model"
	"platform/app/workflow/internal/workflow/repo"
	"platform/pkg/authx"
	"platform/pkg/dbx"
)

// stubOrgFilter 是测试用的数据权限桩，不做任何过滤。 | stubOrgFilter is a test data permission stub that performs no filtering.
type stubOrgFilter struct{}

func (stubOrgFilter) Resolve(context.Context, *authx.Claims) (authx.OrgFilter, error) {
	return authx.OrgFilter{}, nil
}

// TestEmitTaskCreatedEventInTx 验证待办创建与待办事件写在同一事务内： | TestEmitTaskCreatedEventInTx verifies that task creation and task events are written within the same transaction.
// 事务内能读到事件、payload 字段完整、event_id 由 taskID+assigneeID 唯一确定。 | Events within the transaction that can be read, the payload field is complete, and the event_id is uniquely determined by taskID+assigneeID.
// 用例在事务末尾统一回滚，不会污染真实待办与发件箱数据。 | Use cases are uniformly rolled back at the end of the transaction, preventing corruption of the actual backlog and outbox data.
func TestEmitTaskCreatedEventInTx(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("未设置 WORKFLOW_TEST_DSN，跳过 workflow 集成测试")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := dbx.Open(dbx.Options{Driver: "mysql", DSN: dsn})
	if err != nil {
		t.Fatalf("打开测试数据库失败：%v", err)
	}
	defer func() { _ = db.Close() }()

	svc, err := New(Options{TokenIssuer: "platform", TokenSecret: "workflow-integration-test-secret"},
		repo.New(db), stubOrgFilter{})
	if err != nil {
		t.Fatalf("装配流程服务失败：%v", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("开启事务失败：%v", err)
	}
	defer func() { _ = tx.Rollback() }()

	inst := &model.ProcessInst{
		ID:          990000000000000001,
		TenantID:    1,
		ProcKey:     "wf_leave",
		BizType:     "wf_leave",
		BusinessKey: "WF-INTEGRATION-TX-ROLLBACK",
		InitiatorID: 1,
		Status:      model.InstStatusRunning,
	}
	node := &model.ProcessNode{NodeKey: "n1", NodeName: "部门审批"}
	task := &model.ProcessTask{
		TenantID:   1,
		InstID:     inst.ID,
		NodeKey:    node.NodeKey,
		NodeName:   node.NodeName,
		AssigneeID: 7,
		Status:     model.TaskStatusPending,
	}
	if err := svc.repo.CreateTask(ctx, tx, task); err != nil {
		t.Fatalf("事务内创建待办失败：%v", err)
	}
	if task.ID <= 0 {
		t.Fatalf("待办 ID 未回填：%d", task.ID)
	}
	if err := svc.emitTaskCreatedEvent(ctx, tx, inst, node.NodeKey, node.NodeName, task); err != nil {
		t.Fatalf("写入待办事件失败：%v", err)
	}

	eventID := fmt.Sprintf("wf-task-created-%d-%d", task.ID, task.AssigneeID)
	var topic, eventType string
	var raw []byte
	if err := tx.QueryRowContext(ctx,
		`SELECT topic, event_type, payload FROM sys_outbox WHERE event_id = ?`, eventID,
	).Scan(&topic, &eventType, &raw); err != nil {
		t.Fatalf("同一事务内未读到待办事件 %s：%v", eventID, err)
	}
	if topic != model.TopicTaskCreated {
		t.Fatalf("topic 不符：%s", topic)
	}
	if eventType != model.EventTypeTaskCreated {
		t.Fatalf("event_type 不符：%s", eventType)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	payload := make(map[string]any, 16)
	if err := dec.Decode(&payload); err != nil {
		t.Fatalf("解析事件 payload 失败：%v", err)
	}
	want := map[string]string{
		"tenantId":          "1",
		"processInstanceId": fmt.Sprintf("%d", inst.ID),
		"procKey":           "wf_leave",
		"processName":       "wf_leave",
		"taskId":            fmt.Sprintf("%d", task.ID),
		"nodeKey":           "n1",
		"nodeName":          "部门审批",
		"assigneeId":        "7",
		"bizType":           "wf_leave",
		"bizId":             "WF-INTEGRATION-TX-ROLLBACK",
		"initiatorId":       "1",
	}
	for key, expect := range want {
		got, ok := payload[key]
		if !ok {
			t.Fatalf("payload 缺少字段 %s：%v", key, payload)
		}
		if fmt.Sprint(got) != expect {
			t.Fatalf("payload.%s 期望 %s，实际 %v", key, expect, got)
		}
	}
	if _, err := time.Parse(time.RFC3339, fmt.Sprint(payload["createTime"])); err != nil {
		t.Fatalf("payload.createTime 不是 RFC3339：%v", payload["createTime"])
	}

	// 同一 task + assignee 重复写入应被唯一约束忽略，不报错也不产生第二条。 | Duplicate writes for the same task + assignee should be ignored by the unique constraint without error or producing a second entry.
	if err := svc.emitTaskCreatedEvent(ctx, tx, inst, node.NodeKey, node.NodeName, task); err != nil {
		t.Fatalf("重复写入待办事件应幂等忽略，实际报错：%v", err)
	}
	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_outbox WHERE event_id = ?`, eventID).Scan(&count); err != nil {
		t.Fatalf("统计事件条数失败：%v", err)
	}
	if count != 1 {
		t.Fatalf("同一待办事件写入条数期望 1，实际 %d", count)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatalf("回滚事务失败：%v", err)
	}
	var leftover int
	if err := db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM sys_outbox WHERE event_id = ?`, eventID).Scan(&leftover); err != nil {
		t.Fatalf("回滚后查询事件失败：%v", err)
	}
	if leftover != 0 {
		t.Fatalf("回滚后仍残留待办事件 %s：%d 条", eventID, leftover)
	}
}
