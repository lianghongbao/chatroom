package biz

import (
	"context"
	"testing"
)

// TestRegister_NicknameFallsBackToUsername 注册时昵称留空要回退成用户名。
//
// proto 的 RegisterRequest.nickname 写明了「留空回退到 username」。
// 不兜底的后果：注册表单只填用户名和密码时昵称是空串，
// 会话成员列表里显示成「未知用户」——
// 看着像跨服务取资料失败，其实是注册时压根没落上昵称。
func TestRegister_NicknameFallsBackToUsername(t *testing.T) {
	repo := newFakeUserRepo()
	uc := NewUserUsecase(repo, nil, nil, nil, nil, nil, nil, StorageOptions{}, nil)

	id, err := uc.Register(context.Background(), "alice", "secret123", "", "", "", "1.2.3.4")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err := repo.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Nickname != "alice" {
		t.Errorf("Nickname = %q, want %q", got.Nickname, "alice")
	}
}

// TestRegister_NicknameKeptWhenProvided 填了昵称就按填的存，不被用户名覆盖。
func TestRegister_NicknameKeptWhenProvided(t *testing.T) {
	repo := newFakeUserRepo()
	uc := NewUserUsecase(repo, nil, nil, nil, nil, nil, nil, StorageOptions{}, nil)

	id, err := uc.Register(context.Background(), "alice", "secret123", "爱丽丝", "", "", "1.2.3.4")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err := repo.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Nickname != "爱丽丝" {
		t.Errorf("Nickname = %q, want %q", got.Nickname, "爱丽丝")
	}
}

// TestRegister_NicknameWhitespaceFallsBack 只填空格的昵称也算留空。
func TestRegister_NicknameWhitespaceFallsBack(t *testing.T) {
	repo := newFakeUserRepo()
	uc := NewUserUsecase(repo, nil, nil, nil, nil, nil, nil, StorageOptions{}, nil)

	id, err := uc.Register(context.Background(), "bob", "secret123", "   ", "", "", "1.2.3.4")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err := repo.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Nickname != "bob" {
		t.Errorf("Nickname = %q, want %q", got.Nickname, "bob")
	}
}
