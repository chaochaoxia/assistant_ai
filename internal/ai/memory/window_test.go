package memory

import (
	"testing"

	"assistant_ai/internal/model"
	"github.com/cloudwego/eino/schema"
)

func TestBuildHistoryWindow(t *testing.T) {
	msgs := []model.Message{
		{Role: model.RoleUser, Content: "第1条"},
		{Role: model.RoleAssistant, Content: "第2条"},
		{Role: model.RoleUser, Content: "第3条"},
		{Role: model.RoleAssistant, Content: "第4条"},
	}

	got := BuildHistory(msgs, 2)
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if got[0].Role != schema.User || got[0].Content != "第3条" {
		t.Errorf("got[0] = (%s, %q), want (user, 第3条)", got[0].Role, got[0].Content)
	}
	if got[1].Role != schema.Assistant || got[1].Content != "第4条" {
		t.Errorf("got[1] = (%s, %q), want (assistant, 第4条)", got[1].Role, got[1].Content)
	}
}

func TestAutoTitle(t *testing.T) {
	if got := AutoTitle("  卡莎   海克斯4.0 怎么出装  ", 24); got != "卡莎 海克斯4.0 怎么出装" {
		t.Errorf("AutoTitle = %q", got)
	}
	if got := AutoTitle("一二三四五六七八九十", 5); got != "一二三四五..." {
		t.Errorf("AutoTitle truncated = %q", got)
	}
}
