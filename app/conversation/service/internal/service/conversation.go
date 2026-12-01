package service

import (
	"context"

	pb "chatroom/api/conversation/service/v1"
	"chatroom/app/conversation/service/internal/biz"
	"chatroom/pkg/middleware"
)

// ConversationService 会话服务的传输层适配器。
// 只做请求校验、取调用方 uid、DO→DTO 转换。
type ConversationService struct {
	pb.UnimplementedConversationServer

	uc *biz.ConversationUsecase
	// receipts 已读回执用例。为 nil 时回执端点返参数错误 ——
	// 回执是独立能力，不该让整个会话服务起不来。
	receipts *biz.ReadReceiptUsecase
}

// NewConversationService 构造 ConversationService。
// uc 是会话用例
// receipts 是已读回执用例
func NewConversationService(uc *biz.ConversationUsecase, receipts *biz.ReadReceiptUsecase) *ConversationService {
	return &ConversationService{uc: uc, receipts: receipts}
}

// CreateConversation 创建会话。
// ctx 上下文，调用方 uid 从 ctx 取
// req 创建请求
func (s *ConversationService) CreateConversation(ctx context.Context, req *pb.CreateConversationRequest) (*pb.CreateConversationReply, error) {
	if req == nil {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	if len(req.GetMemberIds()) == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	// type 是枚举，未校验的转换会把非法值带进 biz 层。
	typ, err := conversationTypeFromDTO(req.GetType())
	if err != nil {
		return nil, err
	}
	if len(req.GetName()) > biz.MaxConversationNameLen {
		return nil, biz.ErrConversationInvalidArgument
	}
	conv, reused, err := s.uc.CreateConversation(ctx, uid, req.GetMemberIds(), typ, req.GetName())
	if err != nil {
		return nil, err
	}
	return &pb.CreateConversationReply{Conversation: convertConversation(conv), Reused: reused}, nil
}

// conversationTypeFromDTO 把 proto 会话类型转成 biz 类型。
// t proto 枚举值
func conversationTypeFromDTO(t pb.ConversationType) (biz.ConversationType, error) {
	switch t {
	case pb.ConversationType_CONVERSATION_TYPE_UNSPECIFIED:
		// 缺省 —— biz 按成员数推断。
		return 0, nil
	case pb.ConversationType_CONVERSATION_TYPE_SINGLE:
		return biz.ConversationTypeSingle, nil
	case pb.ConversationType_CONVERSATION_TYPE_GROUP:
		return biz.ConversationTypeGroup, nil
	default:
		return 0, biz.ErrConversationInvalidArgument
	}
}

// ListConversations 列出调用方的所有会话。
// ctx 上下文，调用方 uid 从 ctx 取
// req 列表请求，cursor 是上一页游标（首页传空），pageSize 是每页条数
func (s *ConversationService) ListConversations(ctx context.Context, req *pb.ListConversationsRequest) (*pb.ListConversationsReply, error) {
	if req == nil {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	pageSize := clampPageSize(req.GetPageSize())
	convs, next, err := s.uc.ListConversations(ctx, uid, req.GetCursor(), pageSize)
	if err != nil {
		return nil, err
	}
	out := &pb.ListConversationsReply{NextCursor: next, Conversations: make([]*pb.ConversationInfo, 0, len(convs))}
	for _, c := range convs {
		out.Conversations = append(out.Conversations, convertConversation(c))
	}
	return out, nil
}

// GetConversation 查会话详情。
// ctx 上下文，调用方 uid 从 ctx 取
// req 查询请求
func (s *ConversationService) GetConversation(ctx context.Context, req *pb.GetConversationRequest) (*pb.GetConversationReply, error) {
	if req == nil || req.GetId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	conv, err := s.uc.GetConversation(ctx, uid, req.GetId())
	if err != nil {
		return nil, err
	}
	return &pb.GetConversationReply{Conversation: convertConversation(conv)}, nil
}

// AddMembers 往会话加成员。
// ctx 上下文，调用方 uid 从 ctx 取
// req 加成员请求
func (s *ConversationService) AddMembers(ctx context.Context, req *pb.AddMembersRequest) (*pb.AddMembersReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	if len(req.GetMemberIds()) == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	count, added, err := s.uc.AddMembers(ctx, uid, req.GetConversationId(), req.GetMemberIds())
	if err != nil {
		return nil, err
	}
	return &pb.AddMembersReply{MemberCount: count, AddedCount: added}, nil
}

// RemoveMember 踢人。
// ctx 上下文，调用方 uid 从 ctx 取
// req 踢人请求
func (s *ConversationService) RemoveMember(ctx context.Context, req *pb.RemoveMemberRequest) (*pb.RemoveMemberReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetMemberId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	count, err := s.uc.RemoveMember(ctx, uid, req.GetConversationId(), req.GetMemberId())
	if err != nil {
		return nil, err
	}
	return &pb.RemoveMemberReply{MemberCount: count}, nil
}

// LeaveConversation 主动退群。
// ctx 上下文，调用方 uid 从 ctx 取
// req 退群请求
func (s *ConversationService) LeaveConversation(ctx context.Context, req *pb.LeaveConversationRequest) (*pb.LeaveConversationReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	if err := s.uc.LeaveConversation(ctx, uid, req.GetConversationId()); err != nil {
		return nil, err
	}
	return &pb.LeaveConversationReply{}, nil
}

// UpdateConversation 改会话名 / 群头像。
// ctx 上下文，调用方 uid 从 ctx 取
// req 改名请求
func (s *ConversationService) UpdateConversation(ctx context.Context, req *pb.UpdateConversationRequest) (*pb.UpdateConversationReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	conv, err := s.uc.UpdateConversation(ctx, uid, req.GetConversationId(), req.GetName(), req.GetAvatar())
	if err != nil {
		return nil, err
	}
	return &pb.UpdateConversationReply{Conversation: convertConversation(conv)}, nil
}

// GetGroupAvatarUploadToken 签发群头像直传凭证。
// ctx 上下文，调用方 uid 从 ctx 取
// req 签发请求
//
// 客户端拿到表单字段后直接 POST 文件到 OSS，服务端不碰文件字节。
// 仅群主可调用 —— 群主校验在 biz 层。
func (s *ConversationService) GetGroupAvatarUploadToken(ctx context.Context, req *pb.GetGroupAvatarUploadTokenRequest) (*pb.GetGroupAvatarUploadTokenReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	token, err := s.uc.GetGroupAvatarUploadToken(ctx, uid, req.GetConversationId(), req.GetExt())
	if err != nil {
		return nil, err
	}
	return &pb.GetGroupAvatarUploadTokenReply{
		Host:      token.Host,
		Fields:    token.Fields(),
		FileKey:   token.Key,
		PublicUrl: token.PublicUrl,
		ExpireAt:  token.ExpireAt,
		MaxSize:   token.MaxSize,
	}, nil
}

// TransferOwner 转让群主。
// ctx 上下文，调用方 uid 从 ctx 取
// req 转让请求
func (s *ConversationService) TransferOwner(ctx context.Context, req *pb.TransferOwnerRequest) (*pb.TransferOwnerReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetNewOwnerId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	conv, err := s.uc.TransferOwner(ctx, uid, req.GetConversationId(), req.GetNewOwnerId())
	if err != nil {
		return nil, err
	}
	return &pb.TransferOwnerReply{Conversation: convertConversation(conv)}, nil
}

// DissolveConversation 解散会话。
// ctx 上下文，调用方 uid 从 ctx 取
// req 解散请求
func (s *ConversationService) DissolveConversation(ctx context.Context, req *pb.DissolveConversationRequest) (*pb.DissolveConversationReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	if err := s.uc.DissolveConversation(ctx, uid, req.GetConversationId()); err != nil {
		return nil, err
	}
	return &pb.DissolveConversationReply{}, nil
}

// ListMembers 列会话成员。
// ctx 上下文，调用方 uid 从 ctx 取
// req 列表请求
func (s *ConversationService) ListMembers(ctx context.Context, req *pb.ListMembersRequest) (*pb.ListMembersReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	conv, err := s.uc.ListMembers(ctx, uid, req.GetConversationId())
	if err != nil {
		return nil, err
	}
	out := &pb.ListMembersReply{MemberIds: conv.MemberIDs}
	if len(conv.MemberNicknames) > 0 {
		out.MemberNicknames = conv.MemberNicknames
	}
	if len(conv.MemberAvatars) > 0 {
		out.MemberAvatars = conv.MemberAvatars
	}
	return out, nil
}

// GetMemberProfile 查会话成员的公开资料。
// ctx 上下文，调用方 uid 从 ctx 取
// req 查询请求，conversationId 是会话 ID，userId 是被查的成员
func (s *ConversationService) GetMemberProfile(ctx context.Context, req *pb.GetMemberProfileRequest) (*pb.GetMemberProfileReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	uid, ok := middleware.FromContext(ctx)
	if !ok {
		return nil, biz.ErrConversationInvalidArgument
	}
	profile, err := s.uc.GetMemberProfile(ctx, uid, req.GetConversationId(), req.GetUserId())
	if err != nil {
		return nil, err
	}
	return &pb.GetMemberProfileReply{
		Id:        profile.UserID,
		Username:  profile.Username,
		Nickname:  profile.Nickname,
		Avatar:    profile.Avatar,
		CreatedAt: profile.CreatedAt.Unix(),
	}, nil
}

// CheckMembership 查某用户是不是会话成员。
// ctx 上下文
// req 查询请求，userId 是被查的用户 ID
func (s *ConversationService) CheckMembership(ctx context.Context, req *pb.CheckMembershipRequest) (*pb.CheckMembershipReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	isMember, err := s.uc.CheckMembership(ctx, req.GetConversationId(), req.GetUserId())
	if err != nil {
		return nil, err
	}
	return &pb.CheckMembershipReply{IsMember: isMember}, nil
}

// UpdateUnread 增减某成员的会话级未读数。
// ctx 上下文
// req 请求，delta 是增减量（负数表示减少）
func (s *ConversationService) UpdateUnread(ctx context.Context, req *pb.UpdateUnreadRequest) (*pb.UpdateUnreadReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	n, err := s.uc.UpdateUnread(ctx, req.GetConversationId(), req.GetUserId(), req.GetDelta())
	if err != nil {
		return nil, err
	}
	return &pb.UpdateUnreadReply{UnreadCount: n}, nil
}

// UpdateUnreadBatch 批量增减多个成员的会话级未读数，返回成功更新的成员数。
// ctx 上下文
// req 请求
// delta 增减量；消息服务发消息后的 fan-out 用它
func (s *ConversationService) UpdateUnreadBatch(ctx context.Context, req *pb.UpdateUnreadBatchRequest) (*pb.UpdateUnreadBatchReply, error) {
	if req == nil || req.GetConversationId() == 0 || len(req.GetUserIds()) == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	n, err := s.uc.UpdateUnreadBatch(ctx, req.GetConversationId(), req.GetUserIds(), req.GetDelta())
	if err != nil {
		return nil, err
	}
	return &pb.UpdateUnreadBatchReply{Updated: n}, nil
}

// GetUnread 查某成员的会话级未读数。
// ctx 上下文
// req 查询请求，userId 是成员 ID
func (s *ConversationService) GetUnread(ctx context.Context, req *pb.GetUnreadRequest) (*pb.GetUnreadReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	n, err := s.uc.GetUnread(ctx, req.GetConversationId(), req.GetUserId())
	if err != nil {
		return nil, err
	}
	return &pb.GetUnreadReply{UnreadCount: n}, nil
}

// ClearUnread 把某成员的会话级未读数清零。
// ctx 上下文
// req 请求，userId 是成员 ID
func (s *ConversationService) ClearUnread(ctx context.Context, req *pb.ClearUnreadRequest) (*pb.ClearUnreadReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	n, err := s.uc.ClearUnread(ctx, req.GetConversationId(), req.GetUserId())
	if err != nil {
		return nil, err
	}
	return &pb.ClearUnreadReply{UnreadCount: n}, nil
}

// ListUnread 查某用户在所有会话的未读数。
// ctx 上下文
// req 查询请求，userId 是用户 ID
func (s *ConversationService) ListUnread(ctx context.Context, req *pb.ListUnreadRequest) (*pb.ListUnreadReply, error) {
	if req == nil || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	per, err := s.uc.ListUnread(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if per == nil {
		per = map[uint64]uint32{}
	}
	return &pb.ListUnreadReply{PerConversation: per}, nil
}

// ListConversationMembers 列出会话的全部成员（服务间内部接口）。
// ctx 上下文
// req 查询请求
func (s *ConversationService) ListConversationMembers(ctx context.Context, req *pb.ListConversationMembersRequest) (*pb.ListConversationMembersReply, error) {
	if req == nil || req.GetConversationId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	ids, err := s.uc.ListConversationMembers(ctx, req.GetConversationId())
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []string{}
	}
	return &pb.ListConversationMembersReply{MemberIds: ids}, nil
}

// ListUserConversations 列出某个用户参与的所有会话 id（服务间内部接口）。
// ctx 上下文
// req 查询请求，userId 是用户 ID
func (s *ConversationService) ListUserConversations(ctx context.Context, req *pb.ListUserConversationsRequest) (*pb.ListUserConversationsReply, error) {
	if req == nil || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	ids, err := s.uc.ListUserConversations(ctx, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []uint64{}
	}
	return &pb.ListUserConversationsReply{ConversationIds: ids}, nil
}

// MarkMessagesRead 记录已读回执（服务间内部接口）。
// ctx 上下文
// req 标记请求
//
// 只认内部凭证 —— 调用方是 message 服务，不是终端用户。
func (s *ConversationService) MarkMessagesRead(ctx context.Context, req *pb.MarkMessagesReadRequest) (*pb.MarkMessagesReadReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUpToMessageId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	if s.receipts == nil {
		return nil, biz.ErrConversationInvalidArgument
	}
	n, err := s.receipts.MarkRead(ctx, req.GetConversationId(), req.GetUpToMessageId(), req.GetUserId())
	if err != nil {
		return nil, err
	}
	return &pb.MarkMessagesReadReply{MarkedCount: n}, nil
}

// ListReadReceipts 列读了某条消息的成员（服务间内部接口）。
// ctx 上下文
// req 查询请求
func (s *ConversationService) ListReadReceipts(ctx context.Context, req *pb.ListReadReceiptsRequest) (*pb.ListReadReceiptsReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetMessageId() == 0 {
		return nil, biz.ErrConversationInvalidArgument
	}
	if s.receipts == nil {
		return nil, biz.ErrConversationInvalidArgument
	}
	receipts, err := s.receipts.ListReceipts(ctx, req.GetConversationId(), req.GetMessageId())
	if err != nil {
		return nil, err
	}
	out := &pb.ListReadReceiptsReply{Receipts: make([]*pb.ReadReceipt, 0, len(receipts))}
	for _, r := range receipts {
		out.Receipts = append(out.Receipts, &pb.ReadReceipt{
			UserId: r.UserID,
			ReadAt: r.ReadAt.Unix(),
		})
	}
	return out, nil
}

// ListReadMessageIDs 列某成员在某会话里读过的消息 id（服务间内部接口）。
// ctx 上下文
// req 查询请求
func (s *ConversationService) ListReadMessageIDs(ctx context.Context, req *pb.ListReadMessageIDsRequest) (*pb.ListReadMessageIDsReply, error) {
	if req == nil || req.GetConversationId() == 0 || req.GetUserId() == "" {
		return nil, biz.ErrConversationInvalidArgument
	}
	if s.receipts == nil {
		return nil, biz.ErrConversationInvalidArgument
	}
	ids, err := s.receipts.ListReadMessageIDs(ctx, req.GetConversationId(), req.GetUserId())
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []uint64{}
	}
	return &pb.ListReadMessageIDsReply{MessageIds: ids}, nil
}

// convertConversation 把 biz 会话转成 proto 会话信息。
// c 领域模型
func convertConversation(c *biz.Conversation) *pb.ConversationInfo {
	if c == nil {
		return nil
	}
	info := &pb.ConversationInfo{
		Id:          c.ID,
		Type:        conversationTypeToDTO(c.Type),
		Name:        c.Name,
		Avatar:      c.Avatar,
		OwnerId:     c.OwnerID,
		MemberCount: c.MemberCount,
		MemberIds:   c.MemberIDs,
		UpdatedAt:   c.UpdatedAt.Unix(),
		CreatedAt:   c.CreatedAt.Unix(),
	}
	if len(c.MemberNicknames) > 0 {
		info.MemberNicknames = c.MemberNicknames
	}
	if len(c.MemberAvatars) > 0 {
		info.MemberAvatars = c.MemberAvatars
	}
	if !c.LastMessageAt.IsZero() {
		info.LastMessage = c.LastMessage
		info.LastMessageAt = c.LastMessageAt.Unix()
	}
	return info
}

// conversationTypeToDTO 把 biz 会话类型转成 proto 枚举。
// t biz 类型
func conversationTypeToDTO(t biz.ConversationType) pb.ConversationType {
	switch t {
	case biz.ConversationTypeSingle:
		return pb.ConversationType_CONVERSATION_TYPE_SINGLE
	case biz.ConversationTypeGroup:
		return pb.ConversationType_CONVERSATION_TYPE_GROUP
	default:
		return pb.ConversationType_CONVERSATION_TYPE_UNSPECIFIED
	}
}

// clampPageSize 限制每页条数在 1..200，n 越界时回退默认 50。
// n 请求的单页条数
func clampPageSize(n int32) int {
	if n <= 0 || n > 200 {
		return 50
	}
	return int(n)
}
