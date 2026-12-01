package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// 消息表。对应 PRD §5.5。
// 一条记录 = 一条消息。
//
// 消息**不删除** —— 撤回也只是清空内容 + 改状态，记录留着。
// 「这条消息存在过，但已被撤回」这个事实本身要保留：
// 对方看到消息凭空消失会分不清是撤回还是丢消息。
//
// 不建外键：conversation_id 指向的会话可能已解散，消息保留着（历史可查）。
type Message struct {
	ent.Schema
}

// Message 的表注解。
func (Message) Annotations() []schema.Annotation {
	// 把字段 Comment 同步写到 MySQL DDL 的列备注里，便于运维核对语义。
	return []schema.Annotation{
		entsql.WithComments(true),
	}
}

// Message 的字段。
func (Message) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("id").Comment("主键, 自增"),
		field.Uint64("conversation_id").Positive().Comment("会话 id"),
		field.String("sender_id").MaxLen(36).Comment("发送者 uid (UUIDv7 字符串)"),
		// 1=文本 2=图片（图片存 URL）3=表情 4=视频（视频存 URL）
		field.Uint8("type").Default(1).Comment("消息类型 1=文本 2=图片 3=表情 4=视频"),
		// 消息内容。文本消息存原文，图片消息存图片 URL，表情消息存表情字符，
		// 视频消息存视频 URL。
		//
		// TEXT 而不是 VARCHAR —— 聊天内容长度不可控，而且不会拿它做等值查询。
		//
		// 撤回后被清空 —— 撤回的事实靠 status + revoked_at 保留，
		// 原内容不留存。
		field.String("content").Comment("消息内容/图片 URL/视频 URL"),
		field.Time("created_at").Immutable().Default(time.Now).Comment("发送时间"),
		// 消息状态 1=正常 2=已撤回 3=已编辑
		//
		// 缺省 1 —— 老消息（这张表加字段之前落库的）都是正常状态。
		field.Uint8("status").Default(1).Comment("消息状态 1=正常 2=已撤回 3=已编辑"),
		// 撤回时间。没撤回过是 NULL。
		//
		// Optional + Nillable —— 不用零值时间戳占位，
		// 「没撤回过」和「1970 年撤回过」是两回事。
		field.Time("revoked_at").Optional().Nillable().Comment("撤回时间, 未撤回为 NULL"),
		// 最后一次编辑时间。没编辑过是 NULL。
		field.Time("edited_at").Optional().Nillable().Comment("最后编辑时间, 未编辑为 NULL"),
	}
}

// Message 的索引。
func (Message) Indexes() []ent.Index {
	return []ent.Index{
		// 历史消息的主查询路径：某个会话的消息，按 id 倒序。
		// (conversation_id, id) 复合索引天然覆盖 conversation_id + id 的排序，
		// 游标分页直接走它，不用回表排序。
		index.Fields("conversation_id", "id"),
		// 按发送者查（"我发过的消息"）。会话内查询已经够用，这条留给以后。
		index.Fields("sender_id"),
	}
}
