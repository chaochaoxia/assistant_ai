package rewriter

import (
	"context"
	"errors"
	"testing"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/prompt"
	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
)

type stubOptModel struct {
	resp string
	err  error
}

func (m *stubOptModel) Generate(_ context.Context, _ []*schema.Message, _ ...einoModel.Option) (*schema.Message, error) {
	if m.err != nil {
		return nil, m.err
	}
	return schema.AssistantMessage(m.resp, nil), nil
}

func (m *stubOptModel) Stream(_ context.Context, _ []*schema.Message, _ ...einoModel.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, nil
}

func (m *stubOptModel) BindTools(_ []*schema.ToolInfo) error { return nil }

func TestOptimizeAugmentPickL1AndL2(t *testing.T) {
	dict, err := guard.LoadDictionary("configs/lol_dictionary.yaml")
	if err != nil {
		t.Fatalf("LoadDictionary failed: %v", err)
	}
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	llmStub := &stubOptModel{
		resp: `{"optimized_query":"","champion":"无畏战车·厄加特","tier":"黄金","options":["装甲冲击","台风","老练狙神"],"current_augments":[],"current_items":["心之钢","千变者贾修"],"band":"五杀摇滚","enemy_comp":"敌方多名高护甲前排坦克"}`,
	}
	opt := NewQueryOptimizer(dict, llmStub, reg, zap.NewNop(), true, 5*time.Second)

	got := opt.OptimizeAugmentPick(context.Background(), prompt.AugmentPickInput{
		Champion:     "螃蟹",
		Tier:         "金",
		Options:      []string{"装甲冲级", "台风", "老练居神"},
		CurrentItems: []string{"心之钢", "贾修"},
		Band:         "五杀",
		EnemyComp:    "对面三个大肉",
	}, "")

	if got.Champion != "无畏战车·厄加特" || got.Tier != "黄金" || got.Band != "五杀摇滚" {
		t.Errorf("unexpected normalized header fields: %+v", got)
	}
	if len(got.Options) != 3 || got.Options[0] != "装甲冲击" || got.Options[2] != "老练狙神" {
		t.Errorf("expected typo-corrected options, got %+v", got.Options)
	}
	if len(got.CurrentItems) != 2 || got.CurrentItems[1] != "千变者贾修" {
		t.Errorf("expected normalized items, got %+v", got.CurrentItems)
	}
}

func TestOptimizeFallbackToL1OnLLMError(t *testing.T) {
	dict, err := guard.LoadDictionary("configs/lol_dictionary.yaml")
	if err != nil {
		t.Fatalf("LoadDictionary failed: %v", err)
	}
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	opt := NewQueryOptimizer(dict, &stubOptModel{err: errors.New("timeout")}, reg, zap.NewNop(), true, 2*time.Second)

	got := opt.OptimizeChampionGuide(context.Background(), prompt.ChampionGuideInput{
		Champion: "卡沙",
		Band:     "kda",
	}, "")

	if got.Champion != "虚空之女·卡莎" || got.Band != "K/DA" {
		t.Errorf("fallback L1 normalization failed: %+v", got)
	}
}

func TestOptimizeChatSlotExtractionAndRewrite(t *testing.T) {
	dict, err := guard.LoadDictionary("configs/lol_dictionary.yaml")
	if err != nil {
		t.Fatalf("LoadDictionary failed: %v", err)
	}
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	llmStub := &stubOptModel{
		resp: `{"optimized_query":"【海克斯大乱斗4.0】虚空之女·卡莎面对敌方多名高护甲前排坦克时，第三件装备推荐换成什么？","champion":"虚空之女·卡莎","tier":"","options":[],"current_augments":[],"current_items":[],"band":"五杀摇滚","enemy_comp":"敌方多名高护甲前排坦克"}`,
	}
	opt := NewQueryOptimizer(dict, llmStub, reg, zap.NewNop(), true, 5*time.Second)

	got := opt.OptimizeChat(context.Background(), prompt.AramChatInput{
		Message: "对面三个大肉我第三件换啥",
	}, "历史讨论英雄：虚空之女·卡莎，乐队：五杀摇滚")

	if got.Champion != "虚空之女·卡莎" || got.Band != "五杀摇滚" {
		t.Errorf("unexpected extracted slots: %+v", got)
	}
	if got.Message == "对面三个大肉我第三件换啥" {
		t.Errorf("expected rewritten message, got raw: %q", got.Message)
	}
}
