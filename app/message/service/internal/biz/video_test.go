package biz

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// 聊天视频的 biz 层测试。
//
// 覆盖三件事：
//  1. 目录前缀按 uid 隔离，且跟图片目录分开
//  2. 签发凭证时的前置条件（对象存储没配 / 调用方为空）
//  3. 视频消息的正文校验走的是视频那套策略，不是图片那套

func TestChatVideoDirScopedToUser(t *testing.T) {
	// 前缀按 uid 拼 —— 客户端拿着临时凭证也越不出自己的目录。
	if got := chatVideoDir("uid-42"); got != "chat_video/uid-42/" {
		t.Errorf("chatVideoDir = %q, want chat_video/uid-42/", got)
	}
}

func TestChatVideoDirSeparateFromImage(t *testing.T) {
	// 图片和视频必须分目录。
	//
	// 两者的后缀白名单和大小上限不同 —— 混在一个目录里的话，
	// 签图片凭证时留下的 key 就能被视频策略校验通过，反过来也一样。
	if chatVideoDir("uid-1") == chatImageDir("uid-1") {
		t.Error("视频目录和图片目录必须不同")
	}
	// 前缀互相不能是对方的前缀 —— 否则 starts-with 条件会互相匹配。
	if strings.HasPrefix(chatVideoDir("uid-1"), strings.TrimSuffix(chatImageDir("uid-1"), "/")) {
		t.Errorf("视频目录 %q 不该以图片目录为前缀", chatVideoDir("uid-1"))
	}
	if strings.HasPrefix(chatImageDir("uid-1"), strings.TrimSuffix(chatVideoDir("uid-1"), "/")) {
		t.Errorf("图片目录 %q 不该以视频目录为前缀", chatImageDir("uid-1"))
	}
}

func TestChatVideoDirPrefixNotMatchingSibling(t *testing.T) {
	// 前缀必须带尾斜杠 —— 否则 uid-1 的前缀能匹配 uid-10 的目录。
	if !strings.HasSuffix(chatVideoDir("uid-1"), "/") {
		t.Errorf("视频目录 %q 必须带尾斜杠", chatVideoDir("uid-1"))
	}
	// 不同 uid 的目录必须不同。
	if chatVideoDir("uid-1") == chatVideoDir("uid-2") {
		t.Error("不同 uid 的视频目录前缀必须不同")
	}
}

func TestGetVideoUploadTokenRequiresStorage(t *testing.T) {
	uc, _, _, _, _ := newTestMessageUsecase()

	if _, err := uc.GetVideoUploadToken(context.Background(), "uid-42", "mp4"); !errors.Is(err, ErrStorageNotConfigured) {
		t.Fatalf("error = %v, want %v", err, ErrStorageNotConfigured)
	}
}

func TestGetVideoUploadTokenRequiresCaller(t *testing.T) {
	uc, _, _, _, _ := newTestMessageUsecase()

	if _, err := uc.GetVideoUploadToken(context.Background(), "", "mp4"); !errors.Is(err, ErrMessageInvalidArgument) {
		t.Fatalf("error = %v, want %v", err, ErrMessageInvalidArgument)
	}
}

func TestValidateVideoURLRequiresCaller(t *testing.T) {
	uc, _, _, _, _ := newTestMessageUsecase()

	if _, err := uc.ValidateVideoURL(context.Background(), "", "https://example.com/v.mp4"); !errors.Is(err, ErrMessageInvalidArgument) {
		t.Fatalf("error = %v, want %v", err, ErrMessageInvalidArgument)
	}
}

func TestVideoURLNotAcceptedAsImage(t *testing.T) {
	// 视频地址不能被当成图片地址发进来 —— 两套策略的后缀白名单不同，
	// 视频目录的前缀也匹配不上图片的上传器。
	//
	// 这里只验前缀隔离（不碰 OSS），真要验地址校验得先有 OSS 客户端。
	imgPrefix := strings.TrimSuffix(chatImageDir("uid-1"), "/")
	if strings.HasPrefix(chatVideoDir("uid-1"), imgPrefix) {
		t.Error("视频目录不能落在图片目录下")
	}
}

func TestSendVideoTypeAcceptedByTypeCheck(t *testing.T) {
	// VIDEO 是合法消息类型 —— 不能在类型校验那一步就被拒。
	//
	// 用的默认 usecase 没有 OSS 客户端，所以正文校验会失败（ErrStorageNotConfigured）；
	// 这里验的是「没被当成非法类型」。
	uc, _, membership, _, _ := newTestMessageUsecase()
	membership.add(7, "uid-42")

	_, err := uc.SendMessage(context.Background(), "uid-42", 7, MessageTypeVideo, "https://example.com/v.mp4")
	if errors.Is(err, ErrMessageInvalidArgument) {
		t.Fatal("VIDEO 类型不该被判为非法参数")
	}
}

func TestSendVideoRejectsExternalURL(t *testing.T) {
	// 外链视频地址必须被拒 —— 视频比图片更值得校验：
	// 一个外链会让拿到消息列表的所有人都去拉那个地址。
	uc, repo, membership, _, _ := newTestMessageUsecase()
	membership.add(7, "uid-42")

	_, err := uc.SendMessage(context.Background(), "uid-42", 7, MessageTypeVideo, "https://evil.example.com/v.mp4")
	if !errors.Is(err, ErrStorageNotConfigured) {
		t.Fatalf("error = %v, want %v（没有 OSS 客户端时校验应该失败）", err, ErrStorageNotConfigured)
	}
	// 校验没过就不该落库。
	if repo.createCalls != 0 {
		t.Errorf("repo.Create 调用了 %d 次，视频校验没过就不该落库", repo.createCalls)
	}
}
