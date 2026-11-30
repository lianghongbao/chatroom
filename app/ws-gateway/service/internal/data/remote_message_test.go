package data

import (
	"testing"

	messagev1 "chatroom/api/message/service/v1"
)

// TestMessageTypeFromUint8 每个消息类型都要显式映射。
//
// 这个转换漏一个类型，它就掉进 default 变成文本消息 ——
// 表现是视频消息发出去变成正文里一串 URL（视频类型漏过一次）。
//
// 用例表驱动：数字是 WS 帧里 msg_type 的取值（跟 message 服务的枚举对齐）。
func TestMessageTypeFromUint8(t *testing.T) {
	cases := []struct {
		typ  uint8
		want messagev1.MessageType
	}{
		{0, messagev1.MessageType_MESSAGE_TYPE_TEXT},
		{1, messagev1.MessageType_MESSAGE_TYPE_TEXT},
		{2, messagev1.MessageType_MESSAGE_TYPE_IMAGE},
		{3, messagev1.MessageType_MESSAGE_TYPE_EMOJI},
		{4, messagev1.MessageType_MESSAGE_TYPE_VIDEO},
	}
	for _, c := range cases {
		if got := messageTypeFromUint8(c.typ); got != c.want {
			t.Errorf("messageTypeFromUint8(%d) = %v, want %v", c.typ, got, c.want)
		}
	}
}

// TestMessageTypeFromUint8_UnknownFallsBackToText 未知类型按文本处理，
// 不能变成空枚举 —— 空枚举在 message 服务那边会被当成文本，
// 但这里显式返回文本更清楚。
func TestMessageTypeFromUint8_UnknownFallsBackToText(t *testing.T) {
	for _, typ := range []uint8{5, 99, 255} {
		got := messageTypeFromUint8(typ)
		if got != messagev1.MessageType_MESSAGE_TYPE_TEXT {
			t.Errorf("messageTypeFromUint8(%d) = %v, want TEXT", typ, got)
		}
	}
}
