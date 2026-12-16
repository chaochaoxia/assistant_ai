package prompt

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestSeasonContextHotSwitchAcrossAllPrompts(t *testing.T) {
	reg, err := LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	ctx := context.Background()

	// 默认 4.0（音乐季）渲染
	msgs4, err := reg.FormatChampionGuide(ctx, ChampionGuideInput{Champion: "卡莎", Band: "五杀摇滚"})
	if err != nil {
		t.Fatalf("FormatChampionGuide 4.0 failed: %v", err)
	}
	joined4 := joinMessages(msgs4)
	if !strings.Contains(joined4, "4.0（音乐季）") || !strings.Contains(joined4, "八大音乐乐队全局机制") {
		t.Fatalf("expected 4.0 season context in rendered guide prompt, got: %s", joined4)
	}

	// 运行期热切换到 5.0（符文纪元）
	reg.SetSeasonContext(SeasonContext{
		Version:         "5.0",
		SeasonName:      "符文纪元",
		MechanicLabel:   "5.0 阵营羁绊",
		MechanicDesc:    "六大符文阵营全局加成",
		RemovedAugments: "旧海克斯A、旧海克斯B",
		ExtraRules:      "5.0 新增双棱彩连选机制，请重点评估连选收益。",
	})

	guide5, err := reg.FormatChampionGuide(ctx, ChampionGuideInput{Champion: "艾克", Band: "艾欧尼亚"})
	if err != nil {
		t.Fatalf("FormatChampionGuide 5.0 failed: %v", err)
	}
	assertSeason5(t, "champion_guide", joinMessages(guide5), true)

	pick5, err := reg.FormatAugmentPick(ctx, AugmentPickInput{Champion: "卡莎", Tier: "棱彩", Options: []string{"虚幻武器", "秘术冲拳"}, Band: "德玛西亚"})
	if err != nil {
		t.Fatalf("FormatAugmentPick 5.0 failed: %v", err)
	}
	assertSeason5(t, "augment_pick", joinMessages(pick5), true)

	chat5, err := reg.FormatAramChat(ctx, AramChatInput{Message: "艾克怎么出装", Band: "诺克萨斯"})
	if err != nil {
		t.Fatalf("FormatAramChat 5.0 failed: %v", err)
	}
	assertSeason5(t, "aram_chat", joinMessages(chat5), true)

	guard5, err := reg.FormatInputGuard(ctx, InputGuardInput{UserInput: "艾克出什么"})
	if err != nil {
		t.Fatalf("FormatInputGuard 5.0 failed: %v", err)
	}
	assertSeason5(t, "input_guard", joinMessages(guard5), false)

	opt5, err := reg.FormatQueryOptimizer(ctx, QueryOptimizerInput{Scene: "chat", RawQuery: "卡莎怎么玩", Band: "德玛西亚"})
	if err != nil {
		t.Fatalf("FormatQueryOptimizer 5.0 failed: %v", err)
	}
	assertSeason5(t, "query_optimizer", joinMessages(opt5), false)
}

func assertSeason5(t *testing.T, name, text string, expectExtra bool) {
	t.Helper()
	if strings.Contains(text, "4.0") || strings.Contains(text, "音乐季") {
		t.Errorf("%s still contains stale 4.0 / 音乐季 text after hot switch:\n%s", name, text)
	}
	if !strings.Contains(text, "5.0") {
		t.Errorf("%s missing 5.0 after hot switch:\n%s", name, text)
	}
	if expectExtra && !strings.Contains(text, "双棱彩连选机制") {
		t.Errorf("%s missing season_extra_rules after hot switch", name)
	}
}

func joinMessages(msgs []*schema.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}
