package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// 已读回执表。
//
// 一条记录 = "某成员读到了某条消息"。
//
// 为什么存在 conversation 服务而不是 message 服务：已读回执是**会话成员关系**，
// 不是消息属性。数据量是 O(消息数 × 成员数) —— 消息数增长慢，但一个群里
// 可能上千人，回执表比消息表大得多。放 conversation 服务可以跟成员表放一起，
// 不用让 message 服务的消息列表查询被回执表拖慢。
//
// 为什么 message 表不挂「已读」标记：一条消息可能被多个人读，
// 消息本身没法表达「被谁读了」——那是多对多关系，得单独一张表。
type ReadReceipt struct {
	ent.Schema
}

// ReadReceipt 的表注解。
func (ReadReceipt) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.WithComments(true),
	}
}

// ReadReceipt 的字段。
func (ReadReceipt) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("id").Comment("主键, 自增"),
		field.Uint64("conversation_id").Positive().Comment("会话 id"),
		// 被读的消息 id。指向 message 服务的 messages.id —— 跨服务，
		// 所以这里不建外键，靠 repo 保证一致性。
		field.Uint64("message_id").Positive().Comment("被读的消息 id"),
		field.String("user_id").MaxLen(36).Comment("读的人 uid"),
		field.Time("read_at").Immutable().Default(time.Now).Comment("读的时间"),
	}
}

// ReadReceipt 的索引。
func (ReadReceipt) Indexes() []ent.Index {
	return []ent.Index{
		// 同一成员对同一条消息只留一条回执 —— 幂等写入的仲裁者。
		//
		// 没有这个唯一索引的话，重复调用 MarkMessagesRead 会不断插新行，
		// 回执表迅速膨胀，而且 ListReadReceipts 会把同一个人返回多次。
		index.Fields("conversation_id", "message_id", "user_id").Unique(),
		// "这条消息谁读了" —— 列某条消息的回执。
		index.Fields("conversation_id", "message_id"),
		// "这个人读过哪些消息" —— 拼消息列表的 read 标记时用。
		index.Fields("conversation_id", "user_id", "message_id"),
	}
}
