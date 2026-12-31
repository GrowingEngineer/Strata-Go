package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"platform/app/notify/internal/notify/repo"
	"platform/pkg/mqx"
)

// TestEventConsumerIdempotent 用真实 MySQL 验证流程事件转通知与 event_id 幂等。 | TestEventConsumerIdempotent uses real MySQL to verify workflow events converted to notifications and event_id idempotency.
// 未设置 NOTIFY_TEST_DSN 时跳过，避免无数据库环境下 go test 失败。 | Skip when NOTIFY_TEST_DSN is not set to avoid go test failing in environments without a database.
func TestEventConsumerIdempotent(t *testing.T) {
	dsn := os.Getenv("NOTIFY_TEST_DSN")
	if dsn == "" {
		t.Skip("未设置 NOTIFY_TEST_DSN，跳过事件消费幂等集成测试")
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

	r := repo.New(db)
	svc, err := New(Options{TokenSecret: "test-secret", EventDefaultReceiver: 1}, r)
	if err != nil {
		t.Fatalf("创建服务失败: %v", err)
	}
	consumer := NewEventConsumer(svc, nil)
	handler := mqx.WrapIdempotent(repo.NewIdempotent(db), consumer, 0)

	eventID := "test-evt-" + time.Now().Format("20060102150405.000000000")
	payload, err := json.Marshal(ProcessFinishedEvent{
		EventID:           eventID,
		BizID:             "BIZ-" + eventID,
		ProcessInstanceID: 990001,
		Result:            "approved",
		EndTime:           "2026-12-23 22:00:00",
		ProcKey:           "leave_apply",
		BizType:           "wf_leave",
		TenantID:          1,
	})
	if err != nil {
		t.Fatalf("序列化事件失败: %v", err)
	}
	msg := &mqx.Message{
		Topic:   TopicProcessFinished,
		Key:     []byte(eventID),
		Value:   payload,
		Headers: map[string]string{"event_id": eventID},
	}

	if err := handler.Handle(ctx, msg); err != nil {
		t.Fatalf("首次消费失败: %v", err)
	}
	// 重复投递同一 event_id 必须被幂等拦截，不产生第二条消息。 | Repeated submission of the same event_id must be intercepted idempotently, so that a second message is not generated.
	if err := handler.Handle(ctx, msg); err != nil {
		t.Fatalf("重复消费应被幂等拦截且不报错: %v", err)
	}

	var total int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notify_message WHERE tenant_id = 1 AND biz_type = 'wf_leave' AND biz_id = ?`,
		"BIZ-"+eventID).Scan(&total); err != nil {
		t.Fatalf("统计通知消息失败: %v", err)
	}
	if total != 1 {
		t.Fatalf("同一 event_id 应只落 1 条通知，实际 %d 条", total)
	}

	var idemKey int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_idempotent WHERE idem_key = ?`, TopicProcessFinished+":"+eventID).Scan(&idemKey); err != nil {
		t.Fatalf("查询幂等键失败: %v", err)
	}
	if idemKey != 1 {
		t.Fatalf("幂等键应已登记，实际 %d 条", idemKey)
	}
}
