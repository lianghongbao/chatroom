package biz

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeReadReceiptRepo 是 biz.ReadReceiptRepo 的内存替身。
type fakeReadReceiptRepo struct {
	// anchors 存已写的锚点。key 是「会话 id + 用户 id」。
	anchors map[string]uint64
	// receipts 按消息 id 存回执。
	receipts map[uint64][]ReadReceipt
	// markErr 模拟写回执失败。
	markErr error
	// listErr 模拟查回执失败。
	listErr error
	// markCalls 写回执次数。
	markCalls int
}

func newFakeReadReceiptRepo() *fakeReadReceiptRepo {
	return &fakeReadReceiptRepo{
		anchors:  make(map[string]uint64),
		receipts: make(map[uint64][]ReadReceipt),
	}
}

func (r *fakeReadReceiptRepo) MarkRead(_ context.Context, conversationID, upToMessageID uint64, userID string, at time.Time) (uint32, error) {
	r.markCalls++
	if r.markErr != nil {
		return 0, r.markErr
	}
	// 锚点行按 (会话, 消息, 人) 唯一 —— 同一个消息重复标记是幂等的。
	key := anchorKey(conversationID, upToMessageID, userID)
	if _, ok := r.anchors[key]; ok {
		return 0, nil
	}
	r.anchors[key] = upToMessageID
	r.receipts[upToMessageID] = append(r.receipts[upToMessageID], ReadReceipt{
		ConversationID: conversationID,
		MessageID:      upToMessageID,
		UserID:        userID,
		ReadAt:        at,
	})
	return 1, nil
}

func (r *fakeReadReceiptRepo) ListReceipts(_ context.Context, _ uint64, messageID uint64) ([]ReadReceipt, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.receipts[messageID], nil
}

func (r *fakeReadReceiptRepo) ListReadMessageIDs(_ context.Context, conversationID uint64, userID string) ([]uint64, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	// 取最大锚点 —— 它覆盖了所有较小的锚点。
	var max uint64
	for key, anchor := range r.anchors {
		if !strings.HasSuffix(key, "|"+userID) {
			continue
		}
		if anchor > max {
			max = anchor
		}
	}
	if max == 0 {
		return nil, nil
	}
	return []uint64{max}, nil
}

// anchorKey 锚点的 map key。
func anchorKey(conversationID, upToMessageID uint64, userID string) string {
	return strconv.FormatUint(conversationID, 10) + "|" +
		strconv.FormatUint(upToMessageID, 10) + "|" + userID
}

// TestMarkReadRecords 标记已读要落到 repo。
func TestMarkReadRecords(t *testing.T) {
	repo := newFakeReadReceiptRepo()
	uc := NewReadReceiptUsecase(repo)

	n, err := uc.MarkRead(context.Background(), 10, 42, "alice")
	if err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	if n != 1 {
		t.Fatalf("应新增 1 条回执，实际 %d", n)
	}
	if repo.anchors[anchorKey(10, 42, "alice")] != 42 {
		t.Fatalf("锚点应是 42，实际 %d", repo.anchors[anchorKey(10, 42, "alice")])
	}
}

// TestMarkReadIdempotent 重复标记已读是幂等的 —— 返回 0 而不是报错。
func TestMarkReadIdempotent(t *testing.T) {
	repo := newFakeReadReceiptRepo()
	uc := NewReadReceiptUsecase(repo)

	if _, err := uc.MarkRead(context.Background(), 10, 42, "alice"); err != nil {
		t.Fatalf("首次标记应成功，实际 %v", err)
	}
	n, err := uc.MarkRead(context.Background(), 10, 42, "alice")
	if err != nil {
		t.Fatalf("重复标记应幂等，实际 %v", err)
	}
	if n != 0 {
		t.Fatalf("重复标记应返 0，实际 %d", n)
	}
}

// TestMarkReadInvalidArgs 参数缺失返参数错误。
func TestMarkReadInvalidArgs(t *testing.T) {
	uc := NewReadReceiptUsecase(newFakeReadReceiptRepo())

	cases := []struct {
		name          string
		conversation  uint64
		upToMessageID uint64
		userID        string
	}{
		{"会话 id 为 0", 0, 42, "alice"},
		{"消息 id 为 0", 10, 0, "alice"},
		{"用户 id 为空", 10, 42, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := uc.MarkRead(context.Background(), c.conversation, c.upToMessageID, c.userID); err != ErrConversationInvalidArgument {
				t.Fatalf("应返 ErrConversationInvalidArgument，实际 %v", err)
			}
		})
	}
}

// TestListReceipts 查回执返回列表。
func TestListReceipts(t *testing.T) {
	repo := newFakeReadReceiptRepo()
	uc := NewReadReceiptUsecase(repo)

	if _, err := uc.MarkRead(context.Background(), 10, 42, "alice"); err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	receipts, err := uc.ListReceipts(context.Background(), 10, 42)
	if err != nil {
		t.Fatalf("查回执应成功，实际 %v", err)
	}
	if len(receipts) != 1 {
		t.Fatalf("应返 1 条回执，实际 %d", len(receipts))
	}
	if receipts[0].UserID != "alice" {
		t.Fatalf("回执的人应是 alice，实际 %q", receipts[0].UserID)
	}
}

// TestListReadMessageIDs 列读过的消息 id。
func TestListReadMessageIDs(t *testing.T) {
	repo := newFakeReadReceiptRepo()
	uc := NewReadReceiptUsecase(repo)

	if _, err := uc.MarkRead(context.Background(), 10, 30, "alice"); err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	if _, err := uc.MarkRead(context.Background(), 10, 50, "alice"); err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	ids, err := uc.ListReadMessageIDs(context.Background(), 10, "alice")
	if err != nil {
		t.Fatalf("列已读消息应成功，实际 %v", err)
	}
	// 取最大锚点 —— 它覆盖了所有较小的锚点。
	if len(ids) != 1 || ids[0] != 50 {
		t.Fatalf("应返最大锚点 [50]，实际 %v", ids)
	}
}
