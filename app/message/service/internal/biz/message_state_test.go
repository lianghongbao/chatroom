package biz

import (
	"context"
	"testing"
	"time"
)

// fakeStateRepo 是 biz.MessageRepo 的内存替身，只实现状态机用到的方法。
type fakeStateRepo struct {
	// msgs 按 id 存的消息。
	msgs map[uint64]*Message
	// revokeErr 撤回时返回的错误。
	revokeErr error
	// editErr 编辑时返回的错误。
	editErr error
	// revokeCalls 撤回次数。
	revokeCalls int
	// editCalls 编辑次数。
	editCalls int
}

func newFakeStateRepo() *fakeStateRepo {
	return &fakeStateRepo{msgs: make(map[uint64]*Message)}
}

// put 放一条消息进仓库。
func (r *fakeStateRepo) put(m *Message) *Message {
	r.msgs[m.ID] = m
	return m
}

func (r *fakeStateRepo) Create(_ context.Context, m *Message) (*Message, error) {
	return r.put(m), nil
}

func (r *fakeStateRepo) ListByConversation(_ context.Context, _ uint64, _ uint64, _ int) ([]*Message, uint64, error) {
	return nil, 0, nil
}

func (r *fakeStateRepo) ListSince(_ context.Context, _ uint64, _ uint64, _ int) ([]*Message, uint64, bool, error) {
	return nil, 0, false, nil
}

// GetByID 按 id 查消息，找不到返 (nil, nil) —— 不是错误。
func (r *fakeStateRepo) GetByID(_ context.Context, messageID uint64) (*Message, error) {
	m, ok := r.msgs[messageID]
	if !ok {
		return nil, nil
	}
	return m, nil
}

// Revoke 清空 content，状态改 REVOKED，写撤回时间。
func (r *fakeStateRepo) Revoke(_ context.Context, messageID uint64, at time.Time) (*Message, error) {
	if r.revokeErr != nil {
		return nil, r.revokeErr
	}
	r.revokeCalls++
	m, ok := r.msgs[messageID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	m.Status = MessageStatusRevoked
	m.Content = ""
	m.RevokedAt = &at
	return m, nil
}

// Edit 改 content，状态改 EDITED，写编辑时间。
func (r *fakeStateRepo) Edit(_ context.Context, messageID uint64, content string, at time.Time) (*Message, error) {
	if r.editErr != nil {
		return nil, r.editErr
	}
	r.editCalls++
	m, ok := r.msgs[messageID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	m.Status = MessageStatusEdited
	m.Content = content
	m.EditedAt = &at
	return m, nil
}

// fakeReadReceiptRecorder 是 biz.ReadReceiptRecorder 的内存替身。
type fakeReadReceiptRecorder struct {
	// marked 记录 (会话 id, 读到哪条, 谁读的)。
	marked []readMark
	// receipts 按消息 id 存回执。
	receipts map[uint64][]ReadReceipt
	// readIDs 按用户存读过的消息 id。
	readIDs map[string][]uint64
	// err 模拟下游失败。
	err error
}

// readMark 一次标记已读的记录。
type readMark struct {
	conversationID uint64
	upToMessageID  uint64
	userID         string
}

func newFakeReadReceiptRecorder() *fakeReadReceiptRecorder {
	return &fakeReadReceiptRecorder{
		receipts: make(map[uint64][]ReadReceipt),
		readIDs:  make(map[string][]uint64),
	}
}

func (f *fakeReadReceiptRecorder) MarkRead(_ context.Context, conversationID, upToMessageID uint64, userID string) (uint32, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.marked = append(f.marked, readMark{conversationID: conversationID, upToMessageID: upToMessageID, userID: userID})
	f.readIDs[userID] = append(f.readIDs[userID], upToMessageID)
	return 1, nil
}

func (f *fakeReadReceiptRecorder) ListReceipts(_ context.Context, _ uint64, messageID uint64) ([]ReadReceipt, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.receipts[messageID], nil
}

func (f *fakeReadReceiptRecorder) ListReadMessageIDs(_ context.Context, _ uint64, userID string) ([]uint64, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.readIDs[userID], nil
}

// newTestStateUsecase 造一个状态机用例，now 是固定时钟。
// repo 消息仓库
// reader 回执记录器
// now 固定时钟
func newTestStateUsecase(repo MessageRepo, reader ReadReceiptRecorder, unread UnreadCounter, pub MessagePublisher, now time.Time) *StateUsecase {
	uc := NewStateUsecase(repo, reader, unread, pub, StateOptions{}, nil)
	uc.now = func() time.Time { return now }
	return uc
}

// TestRevokeOnlySender 撤回只能由发送者操作。
func TestRevokeOnlySender(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "hi", CreatedAt: now})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	_, err := uc.Revoke(context.Background(), "bob", 1)
	if err != ErrMessageNotSender {
		t.Fatalf("非发送者撤回应返 ErrMessageNotSender，实际 %v", err)
	}
	if repo.revokeCalls != 0 {
		t.Fatalf("非发送者撤回不该落到 repo，实际调用 %d 次", repo.revokeCalls)
	}
}

// TestRevokeWithinWindow 时间窗内可以撤回。
func TestRevokeWithinWindow(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "hi", CreatedAt: now})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	msg, err := uc.Revoke(context.Background(), "alice", 1)
	if err != nil {
		t.Fatalf("时间窗内撤回应成功，实际 %v", err)
	}
	if msg.Status != MessageStatusRevoked {
		t.Fatalf("撤回后状态应是 REVOKED，实际 %d", msg.Status)
	}
	if msg.RevokedAt == nil {
		t.Fatal("撤回后应写撤回时间")
	}
}

// TestRevokeTimeout 超过时间窗拒绝撤回。
func TestRevokeTimeout(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	// 发送于 10 分钟前 —— 超出 2 分钟默认窗。
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "hi", CreatedAt: now.Add(-10 * time.Minute)})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	_, err := uc.Revoke(context.Background(), "alice", 1)
	if err != ErrMessageRevokeTimeout {
		t.Fatalf("超时撤回应返 ErrMessageRevokeTimeout，实际 %v", err)
	}
	if repo.revokeCalls != 0 {
		t.Fatalf("超时撤回不该落到 repo，实际调用 %d 次", repo.revokeCalls)
	}
}

// TestRevokeIdempotent 重复撤回幂等 —— 返回已撤回状态而不是报错。
//
// 客户端网络抖动时重试是常态，报错会让用户以为撤回失败。
func TestRevokeIdempotent(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	revokedAt := now
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Status: MessageStatusRevoked, CreatedAt: now, RevokedAt: &revokedAt})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	msg, err := uc.Revoke(context.Background(), "alice", 1)
	if err != nil {
		t.Fatalf("重复撤回应幂等返回，实际 %v", err)
	}
	if msg.Status != MessageStatusRevoked {
		t.Fatalf("重复撤回后状态应是 REVOKED，实际 %d", msg.Status)
	}
	if repo.revokeCalls != 0 {
		t.Fatalf("重复撤回不该再改库，实际调用 %d 次", repo.revokeCalls)
	}
}

// TestRevokeNotFound 消息不存在返 NotFound。
func TestRevokeNotFound(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	_, err := uc.Revoke(context.Background(), "alice", 999)
	if err != ErrMessageNotFound {
		t.Fatalf("撤回不存在的消息应返 ErrMessageNotFound，实际 %v", err)
	}
}

// TestRevokePublishes 撤回后要广播新状态 —— 客户端据此换占位。
func TestRevokePublishes(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "hi", CreatedAt: now})
	pub := &fakePublisher{}
	uc := newTestStateUsecase(repo, nil, nil, pub, now)

	if _, err := uc.Revoke(context.Background(), "alice", 1); err != nil {
		t.Fatalf("撤回应成功，实际 %v", err)
	}
	if len(pub.published) != 1 {
		t.Fatalf("撤回后应广播 1 次，实际 %d 次", len(pub.published))
	}
	if pub.published[0].Status != MessageStatusRevoked {
		t.Fatalf("广播的状态应是 REVOKED，实际 %d", pub.published[0].Status)
	}
}

// TestRevokePublishFailure 广播失败不影响撤回 —— 状态已落库。
func TestRevokePublishFailure(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "hi", CreatedAt: now})
	pub := &fakePublisher{err: context.DeadlineExceeded}
	uc := newTestStateUsecase(repo, nil, nil, pub, now)

	msg, err := uc.Revoke(context.Background(), "alice", 1)
	if err != nil {
		t.Fatalf("广播失败不该让撤回失败，实际 %v", err)
	}
	if msg.Status != MessageStatusRevoked {
		t.Fatalf("撤回状态应已落库，实际 %d", msg.Status)
	}
}

// TestEditOnlyText 只有文本消息能编辑。
func TestEditOnlyText(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeImage, Content: "https://x/y.png", CreatedAt: now})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	_, err := uc.Edit(context.Background(), "alice", 1, "新内容")
	if err != ErrMessageEditNotSupported {
		t.Fatalf("编辑图片应返 ErrMessageEditNotSupported，实际 %v", err)
	}
}

// TestEditRevokedMessage 撤回过的消息不能编辑。
func TestEditRevokedMessage(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	revokedAt := now
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Status: MessageStatusRevoked, CreatedAt: now, RevokedAt: &revokedAt})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	_, err := uc.Edit(context.Background(), "alice", 1, "新内容")
	if err != ErrMessageRevoked {
		t.Fatalf("编辑撤回过的消息应返 ErrMessageRevoked，实际 %v", err)
	}
}

// TestEditTimeout 超过时间窗拒绝编辑。
func TestEditTimeout(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "hi", CreatedAt: now.Add(-10 * time.Minute)})
	uc := newTestStateUsecase(repo, nil, nil, nil, now)

	_, err := uc.Edit(context.Background(), "alice", 1, "新内容")
	if err != ErrMessageEditTimeout {
		t.Fatalf("超时编辑应返 ErrMessageEditTimeout，实际 %v", err)
	}
}

// TestEditSuccess 编辑成功并广播。
func TestEditSuccess(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	repo.put(&Message{ID: 1, ConversationID: 10, SenderID: "alice", Type: MessageTypeText, Content: "旧内容", CreatedAt: now})
	pub := &fakePublisher{}
	uc := newTestStateUsecase(repo, nil, nil, pub, now)

	msg, err := uc.Edit(context.Background(), "alice", 1, "新内容")
	if err != nil {
		t.Fatalf("编辑应成功，实际 %v", err)
	}
	if msg.Content != "新内容" {
		t.Fatalf("编辑后内容应是「新内容」，实际 %q", msg.Content)
	}
	if msg.Status != MessageStatusEdited {
		t.Fatalf("编辑后状态应是 EDITED，实际 %d", msg.Status)
	}
	if msg.EditedAt == nil {
		t.Fatal("编辑后应写编辑时间")
	}
	if len(pub.published) != 1 {
		t.Fatalf("编辑后应广播 1 次，实际 %d 次", len(pub.published))
	}
}

// TestMarkReadRecords 标记已读要记回执并清未读数。
func TestMarkReadRecords(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	reader := newFakeReadReceiptRecorder()
	unread := newFakeUnreadCounter()
	unread.counts[10] = 5
	uc := newTestStateUsecase(repo, reader, unread, nil, now)

	marked, count, err := uc.MarkRead(context.Background(), "alice", 10, 42, true)
	if err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	if marked != 1 {
		t.Fatalf("应记 1 条回执，实际 %d", marked)
	}
	if count != 0 {
		t.Fatalf("清零后未读数应是 0，实际 %d", count)
	}
	if len(reader.marked) != 1 {
		t.Fatalf("应调 1 次回执记录，实际 %d 次", len(reader.marked))
	}
	if reader.marked[0].upToMessageID != 42 {
		t.Fatalf("回执应记读到 42，实际 %d", reader.marked[0].upToMessageID)
	}
	if reader.marked[0].userID != "alice" {
		t.Fatalf("回执应记 alice，实际 %q", reader.marked[0].userID)
	}
}

// TestMarkReadReceiptFailure 回执记录失败不影响未读数清零。
//
// 未读数是角标，回执是精确记录 —— 两者独立降级比强绑在一起好。
func TestMarkReadReceiptFailure(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	reader := newFakeReadReceiptRecorder()
	reader.err = context.DeadlineExceeded
	unread := newFakeUnreadCounter()
	unread.counts[10] = 5
	uc := newTestStateUsecase(repo, reader, unread, nil, now)

	marked, count, err := uc.MarkRead(context.Background(), "alice", 10, 42, true)
	if err != nil {
		t.Fatalf("回执失败不该让标记已读失败，实际 %v", err)
	}
	if marked != 0 {
		t.Fatalf("回执失败时标记数应是 0，实际 %d", marked)
	}
	if count != 0 {
		t.Fatalf("回执失败也要清未读数，实际未读 %d", count)
	}
}

// TestMarkReadNoReceipt 不指定 up_to_message_id 时只清未读数，不记回执。
func TestMarkReadNoReceipt(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	reader := newFakeReadReceiptRecorder()
	unread := newFakeUnreadCounter()
	unread.counts[10] = 5
	uc := newTestStateUsecase(repo, reader, unread, nil, now)

	marked, count, err := uc.MarkRead(context.Background(), "alice", 10, 0, true)
	if err != nil {
		t.Fatalf("标记已读应成功，实际 %v", err)
	}
	if marked != 0 {
		t.Fatalf("没指定消息 id 时不该记回执，实际 %d 条", marked)
	}
	if count != 0 {
		t.Fatalf("清零后未读数应是 0，实际 %d", count)
	}
	if len(reader.marked) != 0 {
		t.Fatalf("不该调回执记录，实际 %d 次", len(reader.marked))
	}
}

// TestGetReadReceipts 查回执返回列表与人数。
func TestGetReadReceipts(t *testing.T) {
	now := time.Now()
	repo := newFakeStateRepo()
	reader := newFakeReadReceiptRecorder()
	reader.receipts[42] = []ReadReceipt{
		{UserID: "bob", ReadAt: now},
		{UserID: "carol", ReadAt: now},
	}
	uc := newTestStateUsecase(repo, reader, nil, nil, now)

	receipts, count, err := uc.GetReadReceipts(context.Background(), "alice", 10, 42)
	if err != nil {
		t.Fatalf("查回执应成功，实际 %v", err)
	}
	if len(receipts) != 2 {
		t.Fatalf("应返 2 条回执，实际 %d", len(receipts))
	}
	if count != 2 {
		t.Fatalf("人数应是 2，实际 %d", count)
	}
}

// TestStateOptionsDefaults 配置漏填时用默认值，功能不该被关掉。
func TestStateOptionsDefaults(t *testing.T) {
	opts := StateOptions{}
	if opts.revokeWindow() != DefaultRevokeWindow {
		t.Fatalf("零值应回退到默认撤回窗，实际 %v", opts.revokeWindow())
	}
	if opts.editWindow() != DefaultEditWindow {
		t.Fatalf("零值应回退到默认编辑窗，实际 %v", opts.editWindow())
	}
	if !opts.trackReceipts() {
		t.Fatal("零值应保持记录回执（禁用标志的零值是「不禁用」）")
	}
}
