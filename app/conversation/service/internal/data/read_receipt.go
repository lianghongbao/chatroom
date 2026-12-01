package data

import (
	"context"
	"time"

	"chatroom/app/conversation/service/internal/biz"
	"chatroom/app/conversation/service/internal/data/ent"
	"chatroom/app/conversation/service/internal/data/ent/readreceipt"
)

// readReceiptRepo biz.ReadReceiptRepo 的 ent 实现。
//
// 表 read_receipts 上挂 (conversation_id, message_id, user_id) 唯一索引 ——
// 它是「同一条消息被同一个人读多次只留一条回执」的仲裁者。
type readReceiptRepo struct {
	data *Data
}

// NewReadReceiptRepo 构造 biz.ReadReceiptRepo 的 ent 实现。
// d 共享的数据客户端
func NewReadReceiptRepo(d *Data) biz.ReadReceiptRepo {
	return &readReceiptRepo{data: d}
}

// MarkRead 记录「某成员读到了某条消息」。
// ctx 上下文
// conversationID 会话 id
// upToMessageID 读到哪条为止（含）
// userID 读的人 uid
// at 读的时间
// 返回 (新增的回执条数, 错误)。重复标记同一锚点返 0。
//
// 回执要覆盖 (1, upToMessageID] 区间的所有消息，不只是那一条 ——
// 「读到了第 50 条」意味着第 1 到第 50 条都读过了。
//
// 但这个服务不知道消息表长什么样（跨服务），所以拿不到区间内的消息 id。
// 解法：conversation 服务只记「读到了哪条」这一个锚点，展开成逐条记录是
// message 服务的事 —— 它拉消息列表时能自己算出区间。
//
// 这里存的是锚点行：一条 (conversation_id, upToMessageID, user_id) 的记录。
// ListReadMessageIDs 据此反推「这个成员读过的消息 id 区间」。
func (r *readReceiptRepo) MarkRead(ctx context.Context, conversationID, upToMessageID uint64, userID string, at time.Time) (uint32, error) {
	// 已存在同样的锚点就不重复写。
	//
	// 用「查了再插」而不是「插了看报错」—— 后者要处理唯一索引冲突异常，
	// 而这里冲突是正常情况（重复标记已读），不该走错误路径。
	exists, err := r.data.db.ReadReceipt.Query().
		Where(
			readreceipt.ConversationIDEQ(conversationID),
			readreceipt.MessageIDEQ(upToMessageID),
			readreceipt.UserIDEQ(userID),
		).
		Exist(ctx)
	if err != nil {
		return 0, err
	}
	if exists {
		return 0, nil
	}
	err = r.data.db.ReadReceipt.Create().
		SetConversationID(conversationID).
		SetMessageID(upToMessageID).
		SetUserID(userID).
		SetReadAt(at).
		Exec(ctx)
	if err != nil {
		// 并发下两个请求同时通过上面的 Exist 检查 —— 唯一索引挡下一个。
		// 那是正常的（另一个请求刚写下同样的锚点），不算错误。
		if ent.IsConstraintError(err) {
			return 0, nil
		}
		return 0, err
	}
	return 1, nil
}

// ListReceipts 列读了某条消息的成员，按读的时间正序。
// ctx 上下文
// conversationID 会话 id
// messageID 消息 id
// 返回 (回执列表, 错误)。
func (r *readReceiptRepo) ListReceipts(ctx context.Context, conversationID, messageID uint64) ([]biz.ReadReceipt, error) {
	pos, err := r.data.db.ReadReceipt.Query().
		Where(
			readreceipt.ConversationIDEQ(conversationID),
			readreceipt.MessageIDEQ(messageID),
		).
		Order(ent.Asc(readreceipt.FieldReadAt), ent.Asc(readreceipt.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]biz.ReadReceipt, 0, len(pos))
	for _, po := range pos {
		out = append(out, biz.ReadReceipt{
			ConversationID: po.ConversationID,
			MessageID:      po.MessageID,
			UserID:        po.UserID,
			ReadAt:        po.ReadAt,
		})
	}
	return out, nil
}

// ListReadMessageIDs 列某成员在某会话里读过的消息 id，升序。
// ctx 上下文
// conversationID 会话 id
// userID 用户 id
// 返回 (消息 id 列表, 错误)。
//
// 这里存的是锚点（"读到了第 N 条"），所以要反推成区间：
// 读了第 50 条 = 第 1 到第 50 条都读过。
//
// 反推规则：同一个成员在同一会话里可能有多个锚点（比如先读到 30，后又读到 50），
// 取最大的那个锚点 —— 它覆盖了所有较小的锚点。
func (r *readReceiptRepo) ListReadMessageIDs(ctx context.Context, conversationID uint64, userID string) ([]uint64, error) {
	pos, err := r.data.db.ReadReceipt.Query().
		Where(
			readreceipt.ConversationIDEQ(conversationID),
			readreceipt.UserIDEQ(userID),
		).
		Order(ent.Asc(readreceipt.FieldMessageID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	if len(pos) == 0 {
		return nil, nil
	}
	// 最大锚点覆盖了全部 —— 只需要它。
	maxAnchor := pos[len(pos)-1].MessageID

	// 锚点是消息 id，不是「第几条」—— 消息 id 是会话内单调递增的自增主键，
	// 但可能不连续（其他会话的消息也占 id）。
	//
	// 所以这里不能展开成 1..maxAnchor 的连续区间 —— 那样会包含
	// 根本不存在的消息 id。返回锚点本身，让 message 服务自己判断。
	//
	// message 服务拿到的是「读到的最大消息 id」，它按自己的消息列表
	// 过滤出 id <= maxAnchor 的那些 —— 那边有真实的 id 集合。
	return []uint64{maxAnchor}, nil
}

// 编译期断言：repo 必须满足 biz 定义的接口。
var _ biz.ReadReceiptRepo = (*readReceiptRepo)(nil)
