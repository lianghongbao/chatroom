package biz

import (
	"context"
	"log/slog"
	"time"

	"chatroom/app/message/service/internal/conf"
)

// 消息状态机的时间窗默认值。
const (
	// DefaultRevokeWindow 撤回时间窗默认 2 分钟。
	//
	// 微信是 2 分钟，Slack 是 5 分钟。2 分钟是常见选择 ——
	// 够用户反应过来「发错了」，又短到不会让撤回变成「消除证据」的工具。
	DefaultRevokeWindow = 2 * time.Minute
	// DefaultEditWindow 编辑时间窗默认 2 分钟，跟撤回一致。
	DefaultEditWindow = 2 * time.Minute
)

// StateOptions 消息状态机的时间窗配置。
//
// 零值全部按默认处理 —— 配置漏填不会把功能关掉。
type StateOptions struct {
	// RevokeWindow 撤回时间窗。<= 0 用 DefaultRevokeWindow。
	RevokeWindow time.Duration
	// EditWindow 编辑时间窗。<= 0 用 DefaultEditWindow。
	EditWindow time.Duration
	// TrackReadReceiptsDisabled 关掉已读回执记录。
	//
	// **默认开启**（零值是 false = 不禁用）。用「禁用标志」而不是「启用标志」，
	// 是为了让零值落在「功能开着」这一侧 —— 配置漏填时功能仍然可用，
	// 而不是莫名其妙地什么都不记。
	TrackReadReceiptsDisabled bool
}

// revokeWindow 实际生效的撤回时间窗。
func (o StateOptions) revokeWindow() time.Duration {
	if o.RevokeWindow <= 0 {
		return DefaultRevokeWindow
	}
	return o.RevokeWindow
}

// NewStateOptions 把配置翻译成状态机的时间窗选项。
// c 配置里的 message_state 段，为 nil 时全用默认值。
//
// 配置漏填不该把功能关掉 —— 所以这里返回的是「默认值 + 覆盖」，
// 而不是「零值 = 关闭」。
func NewStateOptions(c *conf.MessageState) StateOptions {
	opts := StateOptions{}
	if c == nil {
		return opts
	}
	if w := c.GetRevokeWindow(); w != nil {
		opts.RevokeWindow = w.AsDuration()
	}
	if w := c.GetEditWindow(); w != nil {
		opts.EditWindow = w.AsDuration()
	}
	// track_read_receipts 是 optional —— 没传时保持开启（不记回执的默认行为
	// 反而需要显式关掉）。
	if c.TrackReadReceipts != nil {
		opts.TrackReadReceiptsDisabled = !c.GetTrackReadReceipts()
	}
	return opts
}

// editWindow 实际生效的编辑时间窗。
func (o StateOptions) editWindow() time.Duration {
	if o.EditWindow <= 0 {
		return DefaultEditWindow
	}
	return o.EditWindow
}

// trackReceipts 实际生效的「是否记录已读回执」。
func (o StateOptions) trackReceipts() bool {
	return !o.TrackReadReceiptsDisabled
}

// StateUsecase 消息状态机用例 —— 撤回 / 编辑 / 已读回执。
//
// 跟 MessageUsecase 分开是因为职责不同：MessageUsecase 管「消息怎么发出去」，
// StateUsecase 管「消息发出之后能对它做什么」。两者共享 repo。
type StateUsecase struct {
	repo   MessageRepo
	reader ReadReceiptRecorder
	// unread 未读数读写 —— 标记已读时要顺手清会话级未读数。
	unread UnreadCounter
	// publisher 广播 —— 撤回/编辑后要把新状态推给会话里的其他人。
	//
	// 广播失败**不**让整个操作失败：状态已经落库了，客户端重拉历史就能看到。
	// 广播只是「实时通知」，不是正确性的一部分。
	publisher MessagePublisher
	// opts 时间窗配置。
	opts StateOptions
	// now 时钟。测试里换成固定时钟。
	now func() time.Time
	logger *slog.Logger
}

// NewStateUsecase 构造 StateUsecase。
// repo 消息仓储
// reader 已读回执读写，为 nil 时不记录回执
// unread 未读数读写，为 nil 时不���未读数
// opts 时间窗配置
// logger 日志器，为 nil 时用默认 logger
func NewStateUsecase(repo MessageRepo, reader ReadReceiptRecorder, unread UnreadCounter, publisher MessagePublisher, opts StateOptions, logger *slog.Logger) *StateUsecase {
	if logger == nil {
		logger = slog.Default()
	}
	return &StateUsecase{
		repo:      repo,
		reader:    reader,
		unread:    unread,
		publisher: publisher,
		opts:      opts,
		now:       time.Now,
		logger:    logger,
	}
}

// publishState 广播消息的新状态。msg 是刚变更过的消息。
//
// 失败只记日志 —— 状态已经落库，客户端拉历史也能拿到。
func (uc *StateUsecase) publishState(ctx context.Context, msg *Message) {
	if uc.publisher == nil || msg == nil {
		return
	}
	if err := uc.publisher.Publish(ctx, msg); err != nil {
		uc.logger.WarnContext(ctx, "广播消息状态变更失败",
			"err", err, "message_id", msg.ID, "status", msg.Status)
	}
}

// Revoke 撤回一条消息。
//
// callerID 调用者 ID
// messageID 消息 id
//
// 顺序：查消息 → 验是发送者 → 验时间窗 → 验没撤回过 → 撤回。
//
// 每一步都返回**不同的**错误码，前端才能给出准确的提示：
// 「不是你的消息」「超时了」「已经撤回了」不该混成一句「操作失败」。
func (uc *StateUsecase) Revoke(ctx context.Context, callerID string, messageID uint64) (*Message, error) {
	if uc.repo == nil {
		return nil, ErrMessageInvalidArgument
	}
	if callerID == "" || messageID == 0 {
		return nil, ErrMessageInvalidArgument
	}

	msg, err := uc.repo.GetByID(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, ErrMessageNotFound
	}

	// 只有发送者能撤回自己的消息。
	if msg.SenderID != callerID {
		return nil, ErrMessageNotSender
	}

	// 已撤回的消息不能撤回第二次 —— 幂等返回已撤回状态而不是报错，
	// 让客户端重试（网络抖动导致客户端不知道撤回是否成功）时能拿到确定结果。
	if msg.Status == MessageStatusRevoked {
		return msg, nil
	}

	// 时间窗。窗口从**发送时间**算，不是从「第一次尝试撤回」算 ——
	// 否则反复失败重试会把窗口无限延长。
	now := uc.now()
	if now.Sub(msg.CreatedAt) > uc.opts.revokeWindow() {
		return nil, ErrMessageRevokeTimeout
	}

	revoked, err := uc.repo.Revoke(ctx, messageID, now)
	if err != nil {
		return nil, err
	}
	// 广播新状态 —— 客户端据此把那条消息换成「已撤回」占位。
	uc.publishState(ctx, revoked)
	return revoked, nil
}

// Edit 编辑一条消息的内容。
//
// callerID 调用者 ID
// messageID 消息 id
// content 新内容
//
// 顺序：查消息 → 验是发送者 → 验类型可编辑 → 验时间窗 → 验没撤回 → 编辑。
func (uc *StateUsecase) Edit(ctx context.Context, callerID string, messageID uint64, content string) (*Message, error) {
	if uc.repo == nil {
		return nil, ErrMessageInvalidArgument
	}
	if callerID == "" || messageID == 0 {
		return nil, ErrMessageInvalidArgument
	}
	if content == "" {
		return nil, ErrMessageInvalidArgument
	}
	if len([]rune(content)) > MaxMessageContentLen {
		return nil, ErrMessageContentTooLong
	}

	msg, err := uc.repo.GetByID(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, ErrMessageNotFound
	}

	if msg.SenderID != callerID {
		return nil, ErrMessageNotSender
	}

	// 只有文本消息能编辑。图片 / 表情 / 视频的 content 是 URL 或表情字符，
	// 改了就对不上上传时签的凭证校验 —— 而且改了也没意义，
	// 要换内容直接重发一条。
	if msg.Type != MessageTypeText {
		return nil, ErrMessageEditNotSupported
	}

	// 撤回过的消息不能编辑 —— 撤回的语义是「这条消息不算数了」。
	if msg.Status == MessageStatusRevoked {
		return nil, ErrMessageRevoked
	}

	now := uc.now()
	if now.Sub(msg.CreatedAt) > uc.opts.editWindow() {
		return nil, ErrMessageEditTimeout
	}

	edited, err := uc.repo.Edit(ctx, messageID, content, now)
	if err != nil {
		return nil, err
	}
	// 广播新内容 —— 客户端据此更新那条消息的正文。
	uc.publishState(ctx, edited)
	return edited, nil
}

// MarkRead 标记一批消息已读，并记录已读回执。
//
// callerID 调用者 ID
// conversationID 会话 ID
// upToMessageID 读到哪条为止（含）。0 表示只清未读数，不记回执。
// clearUnread 要不要同时清零会话级未读数。
//
// 返回 (新增的回执条数, 清零后的未读数)。
func (uc *StateUsecase) MarkRead(ctx context.Context, callerID string, conversationID, upToMessageID uint64, clearUnread bool) (uint32, uint32, error) {
	if uc.unread == nil {
		return 0, 0, ErrMessageInvalidArgument
	}
	if callerID == "" || conversationID == 0 {
		return 0, 0, ErrMessageInvalidArgument
	}

	var marked uint32
	// 记回执。失败**不**影响未读数清零 —— 未读数是角标，回执是精确记录，
	// 两者独立降级比强绑在一起好。
	if upToMessageID > 0 && uc.opts.trackReceipts() && uc.reader != nil {
		n, err := uc.reader.MarkRead(ctx, conversationID, upToMessageID, callerID)
		if err != nil {
			uc.logger.WarnContext(ctx, "记录已读回执失败",
				"err", err, "conversation_id", conversationID, "up_to_message_id", upToMessageID)
		} else {
			marked = n
		}
	}

	var unread uint32
	if clearUnread {
		n, err := uc.unread.ClearUnread(ctx, conversationID, callerID)
		if err != nil {
			return marked, 0, err
		}
		unread = n
	} else {
		// 不清的话把当前值读回来 —— 返回值得反映真实状态。
		n, err := uc.unread.GetUnread(ctx, conversationID, callerID)
		if err != nil {
			return marked, 0, err
		}
		unread = n
	}
	return marked, unread, nil
}

// GetReadReceipts 查一条消息的已读回执。
//
// callerID 调用者 ID
// conversationID 会话 ID
// messageID 消息 id
//
// 返回 (回执列表, 读的人数)。
func (uc *StateUsecase) GetReadReceipts(ctx context.Context, callerID string, conversationID, messageID uint64) ([]ReadReceipt, uint32, error) {
	if uc.reader == nil {
		return nil, 0, ErrMessageInvalidArgument
	}
	if callerID == "" || conversationID == 0 || messageID == 0 {
		return nil, 0, ErrMessageInvalidArgument
	}
	receipts, err := uc.reader.ListReceipts(ctx, conversationID, messageID)
	if err != nil {
		return nil, 0, err
	}
	return receipts, uint32(len(receipts)), nil
}

// ReadMessageIDs 列某成员在某会话里读过的消息 id。
//
// callerID 调用者 ID
// conversationID 会话 ID
//
// 给消息列表拼 read 标记用 —— 一次拿回全部，列表渲染时按 id 查表，
// 不用对每条消息问一次。
func (uc *StateUsecase) ReadMessageIDs(ctx context.Context, callerID string, conversationID uint64) ([]uint64, error) {
	if uc.reader == nil {
		return nil, ErrMessageInvalidArgument
	}
	if callerID == "" || conversationID == 0 {
		return nil, ErrMessageInvalidArgument
	}
	return uc.reader.ListReadMessageIDs(ctx, conversationID, callerID)
}
