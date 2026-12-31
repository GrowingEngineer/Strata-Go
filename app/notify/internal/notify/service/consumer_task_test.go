package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"platform/app/notify/internal/notify/repo"
	"platform/pkg/mqx"
)

// TestTaskCreatedConsumerSkipsInvalid 验证缺 tenantId / assigneeId / event_id 的分支： | TestTaskCreatedConsumerSkipsInvalid verifies branches missing tenantId / assigneeId / event_id:
// 前两者跳过且不触库（svc 为 nil 也不会 panic），后者返回明确错误。 | The first two skip and do not hit the database (svc being nil will not panic), while the latter returns a clear error.
func TestTaskCreatedConsumerSkipsInvalid(t *testing.T) {
	consumer := NewTaskCreatedConsumer(nil, nil)
	ctx := context.Background()

	cases := []struct {
		name  string
		evt   TaskCreatedEvent
		key   string
		noKey bool
	}{
		{name: "缺 tenantId", evt: TaskCreatedEvent{AssigneeID: 1, NodeName: "部门审批"}, key: "evt-no-tenant"},
		{name: "缺 assigneeId", evt: TaskCreatedEvent{TenantID: 1, NodeName: "部门审批"}, key: "evt-no-assignee"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			value, err := json.Marshal(c.evt)
			if err != nil {
				t.Fatalf("序列化事件失败: %v", err)
			}
			msg := &mqx.Message{
				Topic:   TopicTaskCreated,
				Key:     []byte(c.key),
				Value:   value,
				Headers: map[string]string{"event_id": c.key},
			}
			if err := consumer.Handle(ctx, msg); err != nil {
				t.Fatalf("无效事件应跳过而非报错: %v", err)
			}
		})
	}

	// 缺 event_id 无法保证幂等，必须报错。 | Missing event_id cannot guarantee idempotency and must report an error.
	value, _ := json.Marshal(TaskCreatedEvent{TenantID: 1, AssigneeID: 1})
	if err := consumer.Handle(ctx, &mqx.Message{Topic: TopicTaskCreated, Value: value}); err == nil {
		t.Fatal("缺少 event_id 应返回错误")
	}

	// 不可解析的消息跳过，不阻断消费。 | Unparseable messages are skipped and do not block consumption.
	bad := &mqx.Message{
		Topic:   TopicTaskCreated,
		Key:     []byte("evt-bad-json"),
		Value:   []byte("{not-json"),
		Headers: map[string]string{"event_id": "evt-bad-json"},
	}
	if err := consumer.Handle(ctx, bad); err != nil {
		t.Fatalf("不可解析事件应跳过: %v", err)
	}
}

// TestTaskCreatedConsumerIdempotent 用真实 MySQL 验证待办事件落库与 event_id 幂等。 | TestTaskCreatedConsumerIdempotent uses real MySQL to verify the idempotency of pending event persistence with event_id.
// 未设置 NOTIFY_TEST_DSN 时跳过；测试产生的数据在结束时清理。 | Skips when NOTIFY_TEST_DSN is not set; test-generated data is cleaned up at the end.
func TestTaskCreatedConsumerIdempotent(t *testing.T) {
	dsn := os.Getenv("NOTIFY_TEST_DSN")
	if dsn == "" {
		t.Skip("未设置 NOTIFY_TEST_DSN，跳过待办事件消费集成测试")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}

	svc, err := New(Options{TokenSecret: "test-secret", EventDefaultReceiver: 1}, repo.New(db))
	if err != nil {
		t.Fatalf("创建服务失败: %v", err)
	}
	handler := mqx.WrapIdempotent(repo.NewIdempotent(db), NewTaskCreatedConsumer(svc, nil), 0)

	eventID := "test-task-evt-" + strings.ReplaceAll(time.Now().Format("20060102150405.000000000"), ".", "")
	bizID := "WF-" + eventID
	payload, err := json.Marshal(TaskCreatedEvent{
		EventID:           eventID,
		TenantID:          1,
		ProcessInstanceID: 990002,
		ProcKey:           "leave_apply",
		ProcessName:       "请假申请",
		TaskID:            9900021,
		NodeKey:           "n1",
		NodeName:          "部门审批",
		AssigneeID:        1,
		BizType:           "wf_leave",
		BizID:             bizID,
		BizTitle:          "张三的请假单",
		InitiatorID:       2,
		CreateTime:        "2026-12-26 16:00:00",
	})
	if err != nil {
		t.Fatalf("序列化事件失败: %v", err)
	}
	msg := &mqx.Message{
		Topic:   TopicTaskCreated,
		Key:     []byte(eventID),
		Value:   payload,
		Headers: map[string]string{"event_id": eventID},
	}

	// 测试结束清理本次产生的消息、发送日志与幂等键，保持基线。 | Clean up the messages, sending logs, and idempotent keys generated in the test to maintain a baseline.
	// 注意：t.Cleanup 在函数返回后才执行，此时上面的 db 可能已关闭， | Note: t.Cleanup is executed after the function returns, by which time the db above may have already been closed.
	// 因此这里单独打开一条连接做清理，避免清理静默失败。 | Therefore, a separate connection is opened here for cleanup to avoid silent failures.
	t.Cleanup(func() {
		cleanDB, err := sql.Open("mysql", dsn)
		if err != nil {
			t.Logf("清理数据失败：打开数据库出错 %v", err)
			return
		}
		defer func() { _ = cleanDB.Close() }()
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		var messageIDs []int64
		rows, err := cleanDB.QueryContext(cleanCtx,
			`SELECT id FROM notify_message WHERE tenant_id = 1 AND biz_type = 'wf_leave' AND biz_id = ?`, bizID)
		if err == nil {
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err == nil {
					messageIDs = append(messageIDs, id)
				}
			}
			_ = rows.Close()
		}
		for _, id := range messageIDs {
			_, _ = cleanDB.ExecContext(cleanCtx, `DELETE FROM notify_send_log WHERE message_id = ?`, id)
			_, _ = cleanDB.ExecContext(cleanCtx, `DELETE FROM notify_message WHERE id = ?`, id)
		}
		_, _ = cleanDB.ExecContext(cleanCtx, `DELETE FROM sys_idempotent WHERE idem_key = ?`, TopicTaskCreated+":"+eventID)
	})

	if err := handler.Handle(ctx, msg); err != nil {
		t.Fatalf("首次消费失败: %v", err)
	}
	// 重复投递同一 event_id 必须被幂等拦截，不产生第二条消息。 | Repeated submission of the same event_id must be intercepted idempotently, so that a second message is not generated.
	if err := handler.Handle(ctx, msg); err != nil {
		t.Fatalf("重复消费应被幂等拦截且不报错: %v", err)
	}

	var messageID int64
	var title, content, templateCode string
	var status, sendStatus int8
	if err := db.QueryRowContext(ctx,
		`SELECT id, title, content, template_code, status, send_status FROM notify_message
		 WHERE tenant_id = 1 AND biz_type = 'wf_leave' AND biz_id = ?`, bizID).
		Scan(&messageID, &title, &content, &templateCode, &status, &sendStatus); err != nil {
		t.Fatalf("查询待办通知失败: %v", err)
	}
	if !strings.Contains(title, "部门审批") {
		t.Fatalf("标题应包含节点名，实际 %q", title)
	}
	if !strings.Contains(content, "请假申请") || !strings.Contains(content, bizID) {
		t.Fatalf("内容应包含流程名与业务单号，实际 %q", content)
	}
	if templateCode != TemplateTaskCreated {
		t.Fatalf("模板编码应为 %s，实际 %s", TemplateTaskCreated, templateCode)
	}
	if status != 0 || sendStatus != 1 {
		t.Fatalf("消息应为未读且发送成功，实际 status=%d send_status=%d", status, sendStatus)
	}

	var sendLogCount int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notify_send_log WHERE message_id = ?`, messageID).Scan(&sendLogCount); err != nil {
		t.Fatalf("统计发送日志失败: %v", err)
	}
	if sendLogCount != 1 {
		t.Fatalf("应写 1 条发送日志，实际 %d 条", sendLogCount)
	}

	var idemKey int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_idempotent WHERE idem_key = ?`, TopicTaskCreated+":"+eventID).Scan(&idemKey); err != nil {
		t.Fatalf("查询幂等键失败: %v", err)
	}
	if idemKey != 1 {
		t.Fatalf("幂等键应已登记，实际 %d 条", idemKey)
	}
}
