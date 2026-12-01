package data

import (
	"context"
	"errors"

	"chatroom/app/message/service/internal/biz"
)

// errNoRemoteConversation 没有可用的下游 conversation 服务。
var errNoRemoteConversation = errors.New("conversation service downstream unavailable")

// errNoRemoteSecret 没配 internal_secret —— 无法通过下游的内部凭证校验。
var errNoRemoteSecret = errors.New("internal secret not configured")

// MembershipAdapter 把 RemoteConversationClient 适配成 biz.ConversationMembershipChecker。
type MembershipAdapter struct {
	cli RemoteConversationClient
}

// NewMembershipAdapter 构造 MembershipAdapter。cli 是下游客户端。
func NewMembershipAdapter(cli RemoteConversationClient) *MembershipAdapter {
	return &MembershipAdapter{cli: cli}
}

// IsMember 查该用户是不是会话成员。
// ctx 上下文
// conversationID 会话 ID
// userID 用户 ID
//
// err 透传给 biz，由 biz 决定拒绝。
func (a *MembershipAdapter) IsMember(ctx context.Context, conversationID uint64, userID string) (bool, error) {
	if a == nil || a.cli == nil {
		return false, errNoRemoteConversation
	}
	return a.cli.CheckMembership(ctx, conversationID, userID)
}

// UnreadAdapter 把 RemoteConversationClient 适配成 biz.UnreadCounter。
type UnreadAdapter struct {
	cli RemoteConversationClient
}

// NewUnreadAdapter 构造 UnreadAdapter。cli 是下游客户端。
func NewUnreadAdapter(cli RemoteConversationClient) *UnreadAdapter {
	return &UnreadAdapter{cli: cli}
}

// GetUnread 查某成员的会话级未读数。
// ctx 上下文
// conversationID 会话 ID
// userID 用户 ID
func (a *UnreadAdapter) GetUnread(ctx context.Context, conversationID uint64, userID string) (uint32, error) {
	if a == nil || a.cli == nil {
		return 0, errNoRemoteConversation
	}
	return a.cli.GetUnread(ctx, conversationID, userID)
}

// IncUnread 给某成员的会话级未读数加 delta，返回更新后的值。
// ctx 上下文
// conversationID 会话 ID
// userID 成员 uid
// delta 增量
func (a *UnreadAdapter) IncUnread(ctx context.Context, conversationID uint64, userID string, delta int32) (uint32, error) {
	if a == nil || a.cli == nil {
		return 0, errNoRemoteConversation
	}
	return a.cli.UpdateUnread(ctx, conversationID, userID, delta)
}

// IncUnreadBatch 给一批成员的会话级未读数加 delta。
// ctx 上下文
// conversationID 会话 ID
// userIDs 成员 ID 列表
// delta 增量
func (a *UnreadAdapter) IncUnreadBatch(ctx context.Context, conversationID uint64, userIDs []string, delta int32) (uint32, error) {
	if a == nil || a.cli == nil {
		return 0, errNoRemoteConversation
	}
	return a.cli.UpdateUnreadBatch(ctx, conversationID, userIDs, delta)
}

// ClearUnread 把未读数清零，返回清零后的值。
// ctx 上下文
// conversationID 会话 ID
// userID 用户 ID
func (a *UnreadAdapter) ClearUnread(ctx context.Context, conversationID uint64, userID string) (uint32, error) {
	if a == nil || a.cli == nil {
		return 0, errNoRemoteConversation
	}
	return a.cli.ClearUnread(ctx, conversationID, userID)
}

// ListUnread 查某 uid 在所有会话的未读数。
// ctx 上下文
// userID 用户 ID
func (a *UnreadAdapter) ListUnread(ctx context.Context, userID string) (map[uint64]uint32, error) {
	if a == nil || a.cli == nil {
		return nil, errNoRemoteConversation
	}
	return a.cli.ListUnread(ctx, userID)
}

// MembersAdapter 把 RemoteConversationClient 适配成 gateway.MemberFetcher。
type MembersAdapter struct {
	cli RemoteConversationClient
}

// NewMembersAdapter 构造 MembersAdapter。cli 是下游客户端。
func NewMembersAdapter(cli RemoteConversationClient) *MembersAdapter {
	return &MembersAdapter{cli: cli}
}

// ListConversationMembers 列出会话的全部成员。
// ctx 上下文
// conversationID 会话 ID
func (a *MembersAdapter) ListConversationMembers(ctx context.Context, conversationID uint64) ([]string, error) {
	if a == nil || a.cli == nil {
		return nil, errNoRemoteConversation
	}
	return a.cli.ListConversationMembers(ctx, conversationID)
}

// MemberListerAdapter 把 RemoteConversationClient 适配成 biz.ConversationMemberLister。
type MemberListerAdapter struct {
	cli RemoteConversationClient
}

// NewMemberListerAdapter 构造 MemberListerAdapter。cli 是下游客户端。
func NewMemberListerAdapter(cli RemoteConversationClient) *MemberListerAdapter {
	return &MemberListerAdapter{cli: cli}
}

// ListConversationMembers 列出会话的全部成员。
// ctx 上下文
// conversationID 会话 ID
func (a *MemberListerAdapter) ListConversationMembers(ctx context.Context, conversationID uint64) ([]string, error) {
	if a == nil || a.cli == nil {
		return nil, errNoRemoteConversation
	}
	return a.cli.ListConversationMembers(ctx, conversationID)
}

// UserConversationListerAdapter 把 RemoteConversationClient 适配成 gateway.UserConversationLister。
type UserConversationListerAdapter struct {
	cli RemoteConversationClient
}

// NewUserConversationListerAdapter 构造 UserConversationListerAdapter。cli 是下游客户端。
func NewUserConversationListerAdapter(cli RemoteConversationClient) *UserConversationListerAdapter {
	return &UserConversationListerAdapter{cli: cli}
}

// ListUserConversations 列某用户参与的所有会话 id。
// ctx 上下文
// userID 用户 ID
func (a *UserConversationListerAdapter) ListUserConversations(ctx context.Context, userID string) ([]uint64, error) {
	if a == nil || a.cli == nil {
		return nil, errNoRemoteConversation
	}
	return a.cli.ListUserConversations(ctx, userID)
}

// ReadReceiptAdapter 把 RemoteConversationClient 适配成 biz.ReadReceiptRecorder。
type ReadReceiptAdapter struct {
	cli RemoteConversationClient
}

// NewReadReceiptAdapter 构造 ReadReceiptAdapter。cli 是下游客户端。
func NewReadReceiptAdapter(cli RemoteConversationClient) *ReadReceiptAdapter {
	return &ReadReceiptAdapter{cli: cli}
}

// MarkRead 记录「某成员读到了某条消息」，返回新增的回执条数。
// ctx 上下文
// conversationID 会话 ID
// upToMessageID 读到哪条为止（含）
// userID 读的人 uid
func (a *ReadReceiptAdapter) MarkRead(ctx context.Context, conversationID, upToMessageID uint64, userID string) (uint32, error) {
	if a == nil || a.cli == nil {
		return 0, errNoRemoteConversation
	}
	return a.cli.MarkRead(ctx, conversationID, upToMessageID, userID)
}

// ListReadMessageIDs 列某成员在某会话里读过的消息 id。
// ctx 上下文
// conversationID 会话 ID
// userID 用户 ID
func (a *ReadReceiptAdapter) ListReadMessageIDs(ctx context.Context, conversationID uint64, userID string) ([]uint64, error) {
	if a == nil || a.cli == nil {
		return nil, errNoRemoteConversation
	}
	return a.cli.ListReadMessageIDs(ctx, conversationID, userID)
}

// ListReceipts 列读了某条消息的成员。
// ctx 上下文
// conversationID 会话 ID
// messageID 消息 id
func (a *ReadReceiptAdapter) ListReceipts(ctx context.Context, conversationID, messageID uint64) ([]biz.ReadReceipt, error) {
	if a == nil || a.cli == nil {
		return nil, errNoRemoteConversation
	}
	return a.cli.ListReceipts(ctx, conversationID, messageID)
}
