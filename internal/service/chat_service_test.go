package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/repo"
	"go.uber.org/zap"
)

type memConversationRepo struct {
	mu    sync.Mutex
	seq   int
	convs map[string]*model.Conversation
}

func newMemConversationRepo() *memConversationRepo {
	return &memConversationRepo{convs: make(map[string]*model.Conversation)}
}

func (m *memConversationRepo) matchOwner(ctx context.Context, c *model.Conversation, userID string) bool {
	if c.UserID != userID {
		return false
	}
	gk := strings.TrimSpace(logger.GuestKeyFromContext(ctx))
	if gk == "" {
		return true
	}
	var meta ConversationMetadata
	_ = json.Unmarshal(c.Metadata, &meta)
	return meta.GuestKey == gk
}

func (m *memConversationRepo) CreateConversation(_ context.Context, conv *model.Conversation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	if conv.ID == "" {
		conv.ID = fmt.Sprintf("conv-%d", m.seq)
	}
	if conv.Title == "" {
		conv.Title = model.DefaultConversationTitle
	}
	now := time.Now()
	conv.CreatedAt = now
	conv.UpdatedAt = now
	cp := *conv
	m.convs[conv.ID] = &cp
	return nil
}

func (m *memConversationRepo) CountConversations(ctx context.Context, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for _, c := range m.convs {
		if m.matchOwner(ctx, c, userID) {
			n++
		}
	}
	return n, nil
}

func (m *memConversationRepo) GetConversation(ctx context.Context, userID, convID string) (*model.Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[convID]
	if !ok || !m.matchOwner(ctx, c, userID) {
		return nil, repo.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (m *memConversationRepo) ListConversations(ctx context.Context, userID string, _, _ int) ([]model.Conversation, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []model.Conversation
	for _, c := range m.convs {
		if m.matchOwner(ctx, c, userID) {
			out = append(out, *c)
		}
	}
	return out, int64(len(out)), nil
}

func (m *memConversationRepo) UpdateConversation(ctx context.Context, userID, convID string, updates map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[convID]
	if !ok || !m.matchOwner(ctx, c, userID) {
		return repo.ErrNotFound
	}
	if title, ok := updates["title"].(string); ok {
		c.Title = title
	}
	return nil
}

func (m *memConversationRepo) DeleteConversation(ctx context.Context, userID, convID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[convID]
	if !ok || !m.matchOwner(ctx, c, userID) {
		return repo.ErrNotFound
	}
	delete(m.convs, convID)
	return nil
}

func (m *memConversationRepo) CreateMessage(_ context.Context, _ *model.Message) error { return nil }
func (m *memConversationRepo) ListMessages(_ context.Context, _, _ string, _ int) ([]model.Message, error) {
	return nil, nil
}

func TestChatServiceConversationLimitsAndDelete(t *testing.T) {
	convRepo := newMemConversationRepo()
	svc := NewChatService(
		convRepo,
		nil,
		nil,
		zap.NewNop(),
		"chase-spark",
		20,
		WithChatConversationLimits(30, 3),
	)

	// 1. 已登录用户最多创建 30 个会话，第 31 个报错，删除 1 个后可继续创建
	userCtx := logger.WithUserRole(context.Background(), model.UserRoleUser)
	var lastUserConvID string
	for i := 1; i <= 30; i++ {
		conv, err := svc.CreateConversation(userCtx, "user-1", CreateConversationInput{Title: fmt.Sprintf("会话%d", i)})
		if err != nil {
			t.Fatalf("user create %d failed: %v", i, err)
		}
		lastUserConvID = conv.ID
	}
	if _, err := svc.CreateConversation(userCtx, "user-1", CreateConversationInput{Title: "超限"}); err == nil {
		t.Fatalf("expected 31st conversation for logged-in user to fail")
	} else {
		var limitErr *ConversationLimitError
		if !errors.As(err, &limitErr) || limitErr.IsGuest || limitErr.Limit != 30 {
			t.Fatalf("unexpected limit error: %v", err)
		}
	}
	if err := svc.DeleteConversation(userCtx, "user-1", lastUserConvID); err != nil {
		t.Fatalf("user delete failed: %v", err)
	}
	if _, err := svc.CreateConversation(userCtx, "user-1", CreateConversationInput{Title: "释放后新建"}); err != nil {
		t.Fatalf("expected create after delete to succeed, got: %v", err)
	}

	// 2. 未登录游客最多创建 3 个会话，不同游客按 guest_key 强隔离，且支持删除释放名额
	guestACtx := logger.WithGuestKey(logger.WithUserRole(context.Background(), model.UserRoleGuest), "ip:1.1.1.1")
	guestBCtx := logger.WithGuestKey(logger.WithUserRole(context.Background(), model.UserRoleGuest), "ip:2.2.2.2")
	const sharedGuestUID = "00000000-0000-0000-0000-000000000002"

	var guestAConvID string
	for i := 1; i <= 3; i++ {
		conv, err := svc.CreateConversation(guestACtx, sharedGuestUID, CreateConversationInput{Title: fmt.Sprintf("游客A-%d", i)})
		if err != nil {
			t.Fatalf("guestA create %d failed: %v", i, err)
		}
		guestAConvID = conv.ID
	}
	if _, err := svc.CreateConversation(guestACtx, sharedGuestUID, CreateConversationInput{Title: "游客A-超限"}); err == nil {
		t.Fatalf("expected 4th conversation for guestA to fail")
	} else {
		var limitErr *ConversationLimitError
		if !errors.As(err, &limitErr) || !limitErr.IsGuest || limitErr.Limit != 3 {
			t.Fatalf("unexpected guest limit error: %v", err)
		}
	}

	// 游客 B 看不到且不能删除游客 A 的会话，自己依然有 3 个额度
	bList, bTotal, err := svc.ListConversations(guestBCtx, sharedGuestUID, 20, 0)
	if err != nil || bTotal != 0 || len(bList) != 0 {
		t.Fatalf("guestB should see 0 conversations, got total=%d len=%d err=%v", bTotal, len(bList), err)
	}
	if err := svc.DeleteConversation(guestBCtx, sharedGuestUID, guestAConvID); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("guestB should not delete guestA conversation, got: %v", err)
	}
	if _, err := svc.CreateConversation(guestBCtx, sharedGuestUID, CreateConversationInput{Title: "游客B-1"}); err != nil {
		t.Fatalf("guestB create should succeed: %v", err)
	}

	// 游客 A 删除自己的 1 个会话后，可再次新建
	if err := svc.DeleteConversation(guestACtx, sharedGuestUID, guestAConvID); err != nil {
		t.Fatalf("guestA delete own conversation failed: %v", err)
	}
	if _, err := svc.CreateConversation(guestACtx, sharedGuestUID, CreateConversationInput{Title: "游客A-释放后新建"}); err != nil {
		t.Fatalf("guestA create after delete failed: %v", err)
	}
}
