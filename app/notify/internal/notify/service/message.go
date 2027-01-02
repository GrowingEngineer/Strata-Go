package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"strata/app/notify/internal/notify/channel"
	"strata/app/notify/internal/notify/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// maxReceivers 限制单次群发接收人数量。 | maxReceivers limits the number of recipients for a single bulk send.
const maxReceivers = 500

// SendInput 是发送通知入参。 | SendInput is the input parameter for sending a notification.
type SendInput struct {
	TemplateCode string            `json:"template_code"`
	Channel      string            `json:"channel"`
	ReceiverIDs  []int64           `json:"receiver_ids"`
	Vars         map[string]string `json:"vars"`
	BizType      string            `json:"biz_type"`
	BizID        string            `json:"biz_id"`
}

// SendResult 是发送结果，含渲染后的标题正文与逐条消息。 | SendResult is the sending result, including the rendered title, content, and each individual message.
type SendResult struct {
	TemplateCode string           `json:"template_code"`
	Channel      string           `json:"channel"`
	Title        string           `json:"title"`
	Content      string           `json:"content"`
	Count        int              `json:"count"`
	Items        []*model.Message `json:"items"`
	MissingVars  []string         `json:"missing_vars,omitempty"`
	Note         string           `json:"note,omitempty"`
}

// Send 按模板批量渲染并落库。 | Send renders in bulk according to the template and stores it in the database.
// INBOX 渠道落库即视为发送成功；EMAIL/SMS/WEBHOOK 置为待发，由发送任务（Dispatcher） | INBOX channels are considered successfully sent once stored; EMAIL/SMS/WEBHOOK are kept pending, handled by the sending task (Dispatcher).
// 消费后回写 send_status。通道未启用时消息保持待发，不伪造投递成功。 | After consumption, write back send_status. When the channel is not enabled, the message remains pending and does not fake a successful delivery.
func (s *Service) Send(ctx context.Context, c *authx.Claims, in *SendInput) (*SendResult, error) {
	if c == nil || c.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing tenant information")
	}
	if in == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "request body cannot be empty")
	}
	code := strings.TrimSpace(in.TemplateCode)
	if code == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "template_code cannot be empty")
	}
	channel := normalizeChannel(in.Channel)
	if !model.IsValidChannel(channel) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "invalid channel: %s; allowed values are INBOX/EMAIL/SMS/WEBHOOK", in.Channel)
	}
	receivers := normalizeReceivers(in.ReceiverIDs)
	if len(receivers) == 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "receiver_ids cannot be empty")
	}
	if len(receivers) > maxReceivers {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "receiver_ids exceeds the limit of %d", maxReceivers)
	}

	tpl, err := s.repo.FindTemplate(ctx, c.CompanyID, code, channel)
	if err != nil {
		return nil, translate(err)
	}
	title, missingTitle := Render(tpl.TitleTpl, in.Vars)
	content, missingContent := Render(tpl.ContentTpl, in.Vars)
	missing := dedupe(append(missingTitle, missingContent...))

	now := s.now()
	items := make([]*model.Message, 0, len(receivers))
	for _, receiver := range receivers {
		msg, err := s.buildMessage(c.CompanyID, code, channel, receiver, title, content, in, now)
		if err != nil {
			return nil, err
		}
		if err := s.repo.CreateMessage(ctx, msg); err != nil {
			return nil, translate(err)
		}
		if err := s.appendSendLog(ctx, msg, now); err != nil {
			return nil, err
		}
		items = append(items, msg)
	}

	res := &SendResult{
		TemplateCode: code,
		Channel:      channel,
		Title:        title,
		Content:      content,
		Count:        len(items),
		Items:        items,
		MissingVars:  missing,
	}
	if channel == model.ChannelInbox {
		res.Note = "INBOX 消息落库即视为送达，接收人可通过 /api/v1/notify/messages 查看"
	} else {
		res.Note = s.externalNote(channel)
	}
	return res, nil
}

// externalNote 描述外部渠道本次落库后的投递预期，如实反映通道是否可用。 | externalNote describes the delivery expectations after this storage for external channels, truthfully reflecting whether the channel is available.
func (s *Service) externalNote(channelName string) string {
	if s.channels == nil {
		return "外部通道未注册，消息保持待发状态"
	}
	adapter, ok := s.channels.Get(channelName)
	if !ok {
		return "外部通道未注册适配器，消息保持待发状态"
	}
	if !adapter.Enabled() {
		return "外部通道未启用（" + adapter.DisabledReason() + "），消息保持待发状态，未标记为发送成功"
	}
	return "外部通道已启用，消息已进入待发队列，由发送任务投递后回写 send_status"
}

// buildMessage 组装单条消息，站内信直接置成功，其余渠道置待发。 | buildMessage assembles a single message; site messages are directly set as successful, while other channels are set as pending.
func (s *Service) buildMessage(tenantID int64, code, channel string, receiver int64,
	title, content string, in *SendInput, now time.Time) (*model.Message, error) {
	id, err := idgen.NextID()
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to generate message primary key: %v", err)
	}
	msg := &model.Message{
		ID:           id,
		TenantID:     tenantID,
		TemplateCode: code,
		Channel:      channel,
		ReceiverID:   receiver,
		Title:        title,
		Content:      content,
		BizType:      strings.TrimSpace(in.BizType),
		BizID:        strings.TrimSpace(in.BizID),
		Status:       model.StatusUnread,
		SendStatus:   model.SendStatusPending,
		RetryCount:   0,
		CreateTime:   now,
	}
	if channel == model.ChannelInbox {
		sendTime := now
		msg.SendStatus = model.SendStatusSuccess
		msg.SendTime = &sendTime
	}
	return msg, nil
}

// appendSendLog 写发送日志：站内信记成功，外部通道记待发并记录真实投递目标。 | appendSendLog writes sending logs: internal messages are marked successful, external channels are marked pending and record the actual delivery target.
func (s *Service) appendSendLog(ctx context.Context, msg *model.Message, now time.Time) error {
	id, err := idgen.NextID()
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to generate send log primary key: %v", err)
	}
	log := &model.SendLog{
		ID:         id,
		TenantID:   msg.TenantID,
		MessageID:  msg.ID,
		Channel:    msg.Channel,
		Target:     s.sendLogTarget(msg),
		Result:     model.SendLogPending,
		CreateTime: now,
	}
	if msg.Channel == model.ChannelInbox {
		log.Result = model.SendLogSuccess
	} else if s.channels != nil {
		if adapter, ok := s.channels.Get(msg.Channel); ok && !adapter.Enabled() {
			log.ErrorMsg = "通道未启用，消息保持待发：" + adapter.DisabledReason()
		} else {
			log.ErrorMsg = "消息已进入待发队列，等待发送任务投递"
		}
	} else {
		log.ErrorMsg = "通道未注册，消息保持待发"
	}
	if err := s.repo.CreateSendLog(ctx, log); err != nil {
		return translate(err)
	}
	return nil
}

// sendLogTarget 解析发送日志的投递目标：优先取通道适配器解析出的邮箱 / 手机号 / 回调地址， | sendLogTarget parses the delivery target for sending logs: it gives priority to the email / phone number / callback address parsed by the channel adapter.
// 解析不到时回落到接收人描述。 | If it cannot be analyzed, fall back to the recipient's description.
func (s *Service) sendLogTarget(msg *model.Message) string {
	if s.channels != nil {
		if adapter, ok := s.channels.Get(msg.Channel); ok && adapter.Enabled() {
			env := &channel.Envelope{
				TenantID:   msg.TenantID,
				MessageID:  msg.ID,
				Channel:    msg.Channel,
				ReceiverID: msg.ReceiverID,
				Title:      msg.Title,
				Content:    msg.Content,
				BizType:    msg.BizType,
				BizID:      msg.BizID,
			}
			if target, err := channel.Resolve(adapter, env); err == nil && target != "" {
				return target
			}
		}
	}
	return receiverTarget(msg.ReceiverID)
}

// ListMy 分页查询当前登录人的消息，status 为 nil 表示不过滤。 | ListMy paginates the query of messages for the currently logged-in user, status being nil means no filtering.
func (s *Service) ListMy(ctx context.Context, c *authx.Claims, status *int8, page dbx.PageReq) (*dbx.PageResp[*model.Message], error) {
	if c == nil || c.CompanyID <= 0 || c.UserID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing tenant or user information")
	}
	if status != nil && *status != model.StatusUnread && *status != model.StatusRead {
		return nil, errcode.New(errcode.CodeInvalidArgument, "status can only be 0 (unread) or 1 (read)")
	}
	list, total, err := s.repo.ListMessages(ctx, c.CompanyID, c.UserID, status, page)
	if err != nil {
		return nil, translate(err)
	}
	resp := dbx.NewPageResp(list, total, page)
	return &resp, nil
}

// UnreadCount 返回当前登录人的未读消息数。 | UnreadCount returns the number of unread messages for the current logged-in user.
func (s *Service) UnreadCount(ctx context.Context, c *authx.Claims) (map[string]any, error) {
	if c == nil || c.CompanyID <= 0 || c.UserID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing tenant or user information")
	}
	total, err := s.repo.CountUnread(ctx, c.CompanyID, c.UserID)
	if err != nil {
		return nil, translate(err)
	}
	return map[string]any{"receiver_id": c.UserID, "unread": total}, nil
}

// MarkRead 标记单条消息已读，重复标记不报错。 | MarkRead marks a single message as read, and repeated marking does not report an error.
func (s *Service) MarkRead(ctx context.Context, c *authx.Claims, id int64) (map[string]any, error) {
	if c == nil || c.CompanyID <= 0 || c.UserID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing tenant or user information")
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid message ID")
	}
	if _, err := s.repo.GetMessage(ctx, c.CompanyID, id); err != nil {
		return nil, translate(err)
	}
	affected, err := s.repo.MarkRead(ctx, c.CompanyID, c.UserID, id, s.now())
	if err != nil {
		return nil, translate(err)
	}
	return map[string]any{"id": id, "updated": affected, "already_read": affected == 0}, nil
}

// MarkAllRead 全部标记已读，返回受影响条数。 | MarkAllRead Mark all as read, returning the number of affected entries.
func (s *Service) MarkAllRead(ctx context.Context, c *authx.Claims) (map[string]any, error) {
	if c == nil || c.CompanyID <= 0 || c.UserID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing tenant or user information")
	}
	affected, err := s.repo.MarkAllRead(ctx, c.CompanyID, c.UserID, s.now())
	if err != nil {
		return nil, translate(err)
	}
	return map[string]any{"receiver_id": c.UserID, "updated": affected}, nil
}

// normalizeReceivers 去重并剔除非法接收人。 | normalizeReceivers Remove duplicates and exclude invalid recipients.
func normalizeReceivers(in []int64) []int64 {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(in))
	out := make([]int64, 0, len(in))
	for _, id := range in {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// receiverTarget 在通道无法解析具体地址时，用接收人描述作为投递目标兜底。 | receiverTarget acts as a fallback delivery target using recipient description when the channel cannot resolve a specific address.
func receiverTarget(receiverID int64) string {
	return "user:" + strconv.FormatInt(receiverID, 10)
}
