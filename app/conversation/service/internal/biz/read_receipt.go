package biz

import (
	"context"
	"time"
)

// ReadReceipt 一条已读回执。
// 「某成员读到了某条消息」。存在 conversation 服务而不是 message 服务 ——
// 「谁读了」是会话成员关系，不是消息属性。
type ReadReceipt struct {
	// ConversationID 会话 id。
	ConversationID uint64
	// MessageID 被读的消息 id。
	MessageID uint64
	// UserID 读的人 uid。
	UserID string
	// ReadAt 读的时间。
	ReadAt time.Time
}

// ReadReceiptRepo 已读回执仓储接口。
type ReadReceiptRepo interface {
	// MarkRead 记录「某成员读到了某条消息」，返回新增的回执条数。
	// 幂等：重复标记同一条消息返回 0（唯一索引仲裁，不插重复行）。
	// upToMessageID 是「读到哪条为止」（含）—— 回执要覆盖 (1, upToMessageID] 区间的所有消息，不只是那一条。
	// ctx 上下文
	// conversationID 会话 id
	// upToMessageID 读到哪条为止（含）
	// userID 读的人 uid
	// at 读的时间
	MarkRead(ctx context.Context, conversationID, upToMessageID uint64, userID string, at time.Time) (uint32, error)
	// ListReceipts 列读了某条消息的成员，按读的时间正序。
	// ctx 上下文
	// conversationID 会话 id
	// messageID 消息 id
	ListReceipts(ctx context.Context, conversationID, messageID uint64) ([]ReadReceipt, error)
	// ListReadMessageIDs 列某成员在某会话里读过的消息 id，升序。
	// ctx 上下文
	// conversationID 会话 id
	// userID 用户 id
	ListReadMessageIDs(ctx context.Context, conversationID uint64, userID string) ([]uint64, error)
}

// ReadReceiptUsecase 已读回执用例。
type ReadReceiptUsecase struct {
	repo ReadReceiptRepo
}

// NewReadReceiptUsecase 构造 ReadReceiptUsecase。
// repo 回执仓储
func NewReadReceiptUsecase(repo ReadReceiptRepo) *ReadReceiptUsecase {
	return &ReadReceiptUsecase{repo: repo}
}

// MarkRead 记录已读回执。
// ctx 上下文
// conversationID 会话 id
// upToMessageID 读到哪条为止（含）
// userID 读的人 uid
// 返回 (新增的回执条数, 错误)。
func (uc *ReadReceiptUsecase) MarkRead(ctx context.Context, conversationID, upToMessageID uint64, userID string) (uint32, error) {
	if uc.repo == nil {
		return 0, ErrConversationInvalidArgument
	}
	if conversationID == 0 || upToMessageID == 0 || userID == "" {
		return 0, ErrConversationInvalidArgument
	}
	return uc.repo.MarkRead(ctx, conversationID, upToMessageID, userID, time.Now())
}

// ListReceipts 列读了某条消息的成员。
// ctx 上下文
// conversationID 会话 id
// messageID 消息 id
// 返回 (回执列表, 错误)。
func (uc *ReadReceiptUsecase) ListReceipts(ctx context.Context, conversationID, messageID uint64) ([]ReadReceipt, error) {
	if uc.repo == nil {
		return nil, ErrConversationInvalidArgument
	}
	if conversationID == 0 || messageID == 0 {
		return nil, ErrConversationInvalidArgument
	}
	return uc.repo.ListReceipts(ctx, conversationID, messageID)
}

// ListReadMessageIDs 列某成员在某会话里读过的消息 id。
// ctx 上下文
// conversationID 会话 id
// userID 用户 id
// 返回 (消息 id 列表, 错误)。
func (uc *ReadReceiptUsecase) ListReadMessageIDs(ctx context.Context, conversationID uint64, userID string) ([]uint64, error) {
	if uc.repo == nil {
		return nil, ErrConversationInvalidArgument
	}
	if conversationID == 0 || userID == "" {
		return nil, ErrConversationInvalidArgument
	}
	return uc.repo.ListReadMessageIDs(ctx, conversationID, userID)
}
