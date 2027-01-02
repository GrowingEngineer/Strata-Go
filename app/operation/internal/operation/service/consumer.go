package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"strata/app/operation/internal/operation/model"
	"strata/app/operation/internal/operation/repo"
	"strata/pkg/errcode"
	"strata/pkg/mqx"
)

// TopicProcessFinished 流程终态事件主题（与 workflow 保持一致，按口径 <prefix>.workflow.<事件>.v1 拼装）。 | TopicProcessFinished Terminal event topic for workflow (consistent with workflow, constructed as <prefix>.workflow.<event>.v1 by perspective).
var TopicProcessFinished = mqx.TopicFor("workflow.process.completed.v1")

// DefaultConsumerGroup 是经营服务消费流程终态事件的消费组。 | DefaultConsumerGroup is the consumer group for consuming end-state events of the business service process.
const DefaultConsumerGroup = "operation-process-finished"

// eventIdempotentTTL 是事件幂等记录的保留时长。 | eventIdempotentTTL is the retention duration for event idempotent records.
const eventIdempotentTTL = 7 * 24 * time.Hour

// ProcessFinishedEvent 是流程终态事件负载（字段与 workflow sys_outbox 一致）。 | ProcessFinishedEvent Payload of process terminal event (fields are consistent with workflow sys_outbox).
type ProcessFinishedEvent struct {
	EventID           string `json:"eventId"`
	BizID             string `json:"bizId"`
	ProcessInstanceID int64  `json:"processInstanceId"`
	Result            string `json:"result"`
	EndTime           string `json:"endTime"`
	ProcKey           string `json:"procKey"`
	BizType           string `json:"bizType"`
	TenantID          int64  `json:"tenantId"`
}

// idempotentStore 将 repo.Idempotent 适配为 mqx.IdempotentStore。 | idempotentStore Adapt repo.Idempotent to mqx.IdempotentStore.
type idempotentStore struct{ inner *repo.Idempotent }

// Exist 判断幂等键是否已处理。 | Exist checks whether the idempotent key has been processed.
func (s idempotentStore) Exist(ctx context.Context, key string) (bool, error) {
	return s.inner.Exist(ctx, key)
}

// Mark 标记幂等键已处理（忽略 TTL，落库由 sys_idempotent 自行保留）。 | Mark Mark idempotent key as processed (ignore TTL, stored by sys_idempotent itself).
func (s idempotentStore) Mark(ctx context.Context, key string, _ time.Duration) error {
	return s.inner.Mark(ctx, key)
}

// handleEvent 处理单条流程终态事件：按 event_id 幂等，回写合同状态。 | handleEvent processes a single workflow terminal event: idempotent by event_id, writes back the contract status.
func (s *Service) handleEvent(ctx context.Context, msg *mqx.Message) error {
	if msg == nil {
		return nil
	}
	var ev ProcessFinishedEvent
	if err := json.Unmarshal(msg.Value, &ev); err != nil {
		return errcode.New(errcode.CodeInvalidArgument, "failed to parse process terminal event").WithCause(err)
	}
	key := eventKey(msg, &ev)
	exist, err := s.idem.Exist(ctx, key)
	if err != nil {
		return err
	}
	if exist {
		return nil
	}
	applied, err := s.ApplyWorkflowResult(ctx, &ev)
	if err != nil {
		return err
	}
	if err := s.idem.Mark(ctx, key); err != nil {
		return err
	}
	slog.InfoContext(ctx, "operation: 处理流程终态事件",
		"event_id", key, "biz_id", ev.BizID, "result", ev.Result, "applied", applied)
	return nil
}

// eventKey 组装事件幂等键：优先 event_id，其次消息 key，最后业务兜底。 | eventKey Assemble event idempotent key: prioritize event_id, then message key, finally business fallback.
func eventKey(msg *mqx.Message, ev *ProcessFinishedEvent) string {
	if ev.EventID != "" {
		return "operation:" + ev.EventID
	}
	if v, ok := msg.Headers["event_id"]; ok && v != "" {
		return "operation:" + v
	}
	if len(msg.Key) > 0 {
		return "operation:" + string(msg.Key)
	}
	return fmt.Sprintf("operation:%d:%s:%s", ev.TenantID, ev.BizID, ev.Result)
}

// ApplyWorkflowResult 依据流程终态回写合同状态，返回是否发生变更（幂等安全）。 | ApplyWorkflowResult Write back contract status based on workflow terminal status, return whether changes occurred (idempotent safe).
func (s *Service) ApplyWorkflowResult(ctx context.Context, ev *ProcessFinishedEvent) (bool, error) {
	if ev == nil {
		return false, nil
	}
	if ev.TenantID <= 0 || ev.BizID == "" {
		return false, errcode.New(errcode.CodeInvalidArgument, "process terminal event is missing tenant or business identifiers")
	}
	if ev.BizType != "" && ev.BizType != model.BizTypeContract {
		return false, nil
	}
	if ev.ProcKey != "" && ev.ProcKey != s.opts.ProcCodeContract {
		return false, nil
	}
	if mapWorkflowStatus(ev.Result) == "" {
		return false, nil
	}
	contract, err := s.repo.GetContractByNo(ctx, s.repo.DB(), ev.TenantID, ev.BizID)
	if err != nil {
		if isNotFound(err) {
			slog.WarnContext(ctx, "operation: 事件对应合同不存在，忽略", "biz_id", ev.BizID, "tenant_id", ev.TenantID)
			return false, nil
		}
		return false, err
	}
	if contract.Status != model.ContractStatusRunning {
		return false, nil
	}
	if contract.ProcessInstID != nil && ev.ProcessInstanceID > 0 && *contract.ProcessInstID != ev.ProcessInstanceID {
		slog.WarnContext(ctx, "operation: 事件流程实例与合同不一致，忽略",
			"contract_no", contract.ContractNo, "expect", *contract.ProcessInstID, "got", ev.ProcessInstanceID)
		return false, nil
	}
	return s.applyWorkflowResult(ctx, contract, ev.Result)
}

// RunEventConsumer 订阅流程终态事件，直到 ctx 结束。 | RunEventConsumer Subscribe to end-state events of the process until ctx ends.
func (s *Service) RunEventConsumer(ctx context.Context, cfg mqx.Config, logger *slog.Logger) error {
	consumer, err := mqx.NewConsumer(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = consumer.Close() }()

	handler := mqx.WrapIdempotent(idempotentStore{inner: s.idem},
		mqx.HandlerFunc(s.handleEvent), eventIdempotentTTL)
	errCh := make(chan error, 1)
	go func() {
		errCh <- consumer.Subscribe(ctx, []string{TopicProcessFinished}, handler)
	}()
	if logger != nil {
		logger.Info("operation: 已订阅流程终态事件", "topic", TopicProcessFinished, "group", cfg.GroupID)
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-errCh:
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
}

// SyncRunningOnce 兜底同步审批中的合同：拉取 workflow 实例终态并回写。 | SyncRunningOnce fallback synchronization of contracts under approval: fetch the final state of the workflow instance and write it back.
func (s *Service) SyncRunningOnce(ctx context.Context) (int, int, error) {
	contracts, err := s.repo.ListRunningContracts(ctx, 50)
	if err != nil {
		return 0, 0, err
	}
	updated := 0
	for i := range contracts {
		contract := contracts[i]
		if contract.ProcessInstID == nil || *contract.ProcessInstID <= 0 {
			continue
		}
		status, serr := s.fetchInstanceStatus(ctx, contract.TenantID, *contract.ProcessInstID)
		if serr != nil {
			slog.WarnContext(ctx, "operation: 同步合同状态失败",
				"contract_no", contract.ContractNo, "inst_id", *contract.ProcessInstID, "error", serr)
			continue
		}
		if status == "" {
			continue
		}
		if mapWorkflowStatus(status) == "" {
			continue
		}
		changed, aerr := s.applyWorkflowResult(ctx, &contract, status)
		if aerr != nil {
			slog.WarnContext(ctx, "operation: 回写合同状态失败", "contract_no", contract.ContractNo, "error", aerr)
			continue
		}
		if changed {
			updated++
		}
	}
	return len(contracts), updated, nil
}

// fetchInstanceStatus 读取流程实例状态：优先直连 workflow，未注入时回退 gateway。 | fetchInstanceStatus Read process instance status: prioritize direct connection to workflow, fallback to gateway if not injected.
func (s *Service) fetchInstanceStatus(ctx context.Context, tenantID, instID int64) (string, error) {
	token, err := s.pollerToken(tenantID)
	if err != nil {
		return "", err
	}
	if s.wfDir != nil {
		if detail, derr := s.wfDir.getInstance(ctx, token, instID); derr == nil && detail != nil && detail.Inst != nil {
			return detail.Inst.Status, nil
		} else if derr != nil {
			slog.WarnContext(ctx, "operation: 直连 workflow 查询实例失败，回退 gateway", "inst_id", instID, "error", derr)
		}
	}
	if s.wf == nil {
		return "", nil
	}
	detail, err := s.wf.getInstance(ctx, token, instID)
	if err != nil {
		return "", err
	}
	if detail == nil || detail.Inst == nil {
		return "", nil
	}
	return detail.Inst.Status, nil
}

// RunStatusPoller 每 interval 执行一次兜底轮询，直到 ctx 结束。 | RunStatusPoller Perform fallback polling every interval until ctx ends.
func (s *Service) RunStatusPoller(ctx context.Context, logger *slog.Logger) {
	interval := s.pollInterval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	if logger != nil {
		logger.Info("operation: 兜底轮询已启动", "interval", interval.String())
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			scanned, updated, err := s.SyncRunningOnce(ctx)
			if logger == nil {
				continue
			}
			if err != nil {
				logger.WarnContext(ctx, "operation: 兜底轮询失败", "error", err)
				continue
			}
			if scanned > 0 {
				logger.InfoContext(ctx, "operation: 兜底轮询完成", "scanned", scanned, "updated", updated)
			}
		}
	}
}
