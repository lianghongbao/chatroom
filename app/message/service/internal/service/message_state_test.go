package service

import (
	"context"
	"testing"
	"time"

	pb "chatroom/api/message/service/v1"
	"chatroom/app/message/service/internal/biz"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
)

// fakeReceiptRecorder 是 biz.ReadReceiptRecorder 的替身。
type fakeReceiptRecorder struct {
	// marked 记录标记过的 (会话 id, 读到哪条, 谁读的)。
	marked []struct {
		conversationID uint64
		upToMessageID  uint64
		userID         string
	}
	// receipts 按消息 id 存回执。
	receipts map[uint64][]biz.ReadReceipt
}

func newFakeReceiptRecorder() *fakeReceiptRecorder {
	return &fakeReceiptRecorder{receipts: make(map[uint64][]biz.ReadReceipt)}
}

func (f *fakeReceiptRecorder) MarkRead(_ context.Context, conversationID, upToMessageID uint64, userID string) (uint32, error) {
	f.marked = append(f.marked, struct {
		conversationID uint64
		upToMessageID  uint64
		userID         string
	}{conversationID, upToMessageID, userID})
	return 1, nil
}

func (f *fakeReceiptRecorder) ListReceipts(_ context.Context, _ uint64, messageID uint64) ([]biz.ReadReceipt, error) {
	return f.receipts[messageID], nil
}

func (f *fakeReceiptRecorder) ListReadMessageIDs(_ context.Context, _ uint64, _ string) ([]uint64, error) {
	return nil, nil
}

// newStateService 造一个带状态机的 service。repo 是消息仓库，reader 是回执记录器。
func newStateService(repo *fakeMessageRepo, reader *fakeReceiptRecorder) *MessageService {
	uc := biz.NewMessageUsecase(repo, fakeMembership{isMember: true}, &fakePublisher{}, &fakeUnread{}, fakeMemberLister{}, biz.StorageOptions{}, nil)
	state := biz.NewStateUsecase(repo, reader, &fakeUnread{}, &fakePublisher{}, biz.StateOptions{}, nil)
	return NewMessageService(uc, state)
}

// TestServiceMessage_Revoke 撤回端点把消息状态返回给客户端。
func TestServiceMessage_Revoke(t *testing.T) {
	now := time.Now()
	repo := &fakeMessageRepo{getRet: &biz.Message{
		ID: 1, ConversationID: 10, SenderID: "alice", Type: biz.MessageTypeText,
		Content: "hi", CreatedAt: now,
	}}
	repo.revokeRet = &biz.Message{
		ID: 1, ConversationID: 10, SenderID: "alice", Type: biz.MessageTypeText,
		Status: biz.MessageStatusRevoked, CreatedAt: now,
	}
	s := newStateService(repo, newFakeReceiptRecorder())

	reply, err := s.RevokeMessage(convAuthedCtx(t, "alice"), &pb.RevokeMessageRequest{MessageId: 1})
	if err != nil {
		t.Fatalf("撤回应成功，实际 %v", err)
	}
	if reply.GetMessage().GetStatus() != pb.MessageStatus_MESSAGE_STATUS_REVOKED {
		t.Fatalf("返回的状态应是 REVOKED，实际 %v", reply.GetMessage().GetStatus())
	}
}

// TestServiceMessage_Revoke_NilRequest 参数缺失返参数错误。
func TestServiceMessage_Revoke_NilRequest(t *testing.T) {
	s := newStateService(&fakeMessageRepo{}, newFakeReceiptRecorder())
	if _, err := s.RevokeMessage(context.Background(), nil); !kratoserrors.IsBadRequest(err) {
		t.Fatalf("error = %v, want bad request", err)
	}
}

// TestServiceMessage_Revoke_NoAuth 没登录返参数错误。
func TestServiceMessage_Revoke_NoAuth(t *testing.T) {
	s := newStateService(&fakeMessageRepo{}, newFakeReceiptRecorder())
	if _, err := s.RevokeMessage(context.Background(), &pb.RevokeMessageRequest{MessageId: 1}); !kratoserrors.IsBadRequest(err) {
		t.Fatalf("error = %v, want bad request", err)
	}
}

// TestServiceMessage_Edit 编辑端点返回编辑后的消息。
func TestServiceMessage_Edit(t *testing.T) {
	now := time.Now()
	repo := &fakeMessageRepo{getRet: &biz.Message{
		ID: 1, ConversationID: 10, SenderID: "alice", Type: biz.MessageTypeText,
		Content: "旧内容", CreatedAt: now,
	}}
	repo.editRet = &biz.Message{
		ID: 1, ConversationID: 10, SenderID: "alice", Type: biz.MessageTypeText,
		Content: "新内容", Status: biz.MessageStatusEdited, CreatedAt: now,
	}
	s := newStateService(repo, newFakeReceiptRecorder())

	reply, err := s.EditMessage(convAuthedCtx(t, "alice"), &pb.EditMessageRequest{MessageId: 1, Content: "新内容"})
	if err != nil {
		t.Fatalf("编辑应成功，实际 %v", err)
	}
	if reply.GetMessage().GetContent() != "新内容" {
		t.Fatalf("返回的内容应是「新内容」，实际 %q", reply.GetMessage().GetContent())
	}
	if reply.GetMessage().GetStatus() != pb.MessageStatus_MESSAGE_STATUS_EDITED {
		t.Fatalf("返回的状态应是 EDITED，实际 %v", reply.GetMessage().GetStatus())
	}
}

// TestServiceMessage_MarkMessagesRead 标记已读要落回执。
func TestServiceMessage_MarkMessagesRead(t *testing.T) {
	repo := &fakeMessageRepo{}
	reader := newFakeReceiptRecorder()
	s := newStateService(repo, reader)

	reply, err := s.MarkMessagesRead(convAuthedCtx(t, "alice"), &pb.MarkMessagesReadRequest{
		ConversationId: 10,
		UpToMessageId:  42,
	})
	if err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	if reply.GetMarkedCount() != 1 {
		t.Fatalf("应标记 1 条，实际 %d", reply.GetMarkedCount())
	}
	if len(reader.marked) != 1 {
		t.Fatalf("应调 1 次回执记录，实际 %d 次", len(reader.marked))
	}
	if reader.marked[0].userID != "alice" {
		t.Fatalf("回执的人应是 alice，实际 %q", reader.marked[0].userID)
	}
}

// TestServiceMessage_MarkMessagesRead_ClearUnreadDefault 没传 clear_unread 时按清零处理。
//
// optional bool 的意义就在这儿 —— 客户端不传时默认清角标。
func TestServiceMessage_MarkMessagesRead_ClearUnreadDefault(t *testing.T) {
	repo := &fakeMessageRepo{}
	unread := &fakeUnread{}
	unread.per = map[uint64]uint32{10: 5}
	reader := newFakeReceiptRecorder()
	uc := biz.NewMessageUsecase(repo, fakeMembership{isMember: true}, &fakePublisher{}, unread, fakeMemberLister{}, biz.StorageOptions{}, nil)
	state := biz.NewStateUsecase(repo, reader, unread, &fakePublisher{}, biz.StateOptions{}, nil)
	s := NewMessageService(uc, state)

	reply, err := s.MarkMessagesRead(convAuthedCtx(t, "alice"), &pb.MarkMessagesReadRequest{
		ConversationId: 10,
		UpToMessageId:  42,
	})
	if err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	if reply.GetUnreadCount() != 0 {
		t.Fatalf("没传 clear_unread 时应清零未读数，实际 %d", reply.GetUnreadCount())
	}
}

// TestServiceMessage_GetReadReceipts 查回执返回列表与人数。
func TestServiceMessage_GetReadReceipts(t *testing.T) {
	repo := &fakeMessageRepo{}
	reader := newFakeReceiptRecorder()
	reader.receipts[42] = []biz.ReadReceipt{
		{UserID: "bob", ReadAt: time.Now()},
		{UserID: "carol", ReadAt: time.Now()},
	}
	s := newStateService(repo, reader)

	reply, err := s.GetReadReceipts(convAuthedCtx(t, "alice"), &pb.GetReadReceiptsRequest{
		ConversationId: 10,
		MessageId:      42,
	})
	if err != nil {
		t.Fatalf("查回执应成功，实际 %v", err)
	}
	if reply.GetReadCount() != 2 {
		t.Fatalf("人数应是 2，实际 %d", reply.GetReadCount())
	}
	if len(reply.GetReceipts()) != 2 {
		t.Fatalf("应返 2 条回执，实际 %d", len(reply.GetReceipts()))
	}
	if reply.GetReceipts()[0].GetUserId() != "bob" {
		t.Fatalf("第一条应是 bob，实际 %q", reply.GetReceipts()[0].GetUserId())
	}
}

// TestConvertMessageInfo_Status 转换要带上状态与时间戳。
func TestConvertMessageInfo_Status(t *testing.T) {
	now := time.Now()
	revokedAt := now
	info := convertMessageInfo(&biz.Message{
		ID: 1, Type: biz.MessageTypeText, Status: biz.MessageStatusRevoked,
		CreatedAt: now, RevokedAt: &revokedAt,
	})
	if info.GetStatus() != pb.MessageStatus_MESSAGE_STATUS_REVOKED {
		t.Fatalf("状态应是 REVOKED，实际 %v", info.GetStatus())
	}
	if info.GetRevokedAt() == 0 {
		t.Fatal("撤回时间不该是 0")
	}
	// 未编辑时 edited_at 应该是 0 —— 不能被当成「1970 年编辑过」。
	if info.GetEditedAt() != 0 {
		t.Fatalf("没编辑时 edited_at 应是 0，实际 %d", info.GetEditedAt())
	}
}
