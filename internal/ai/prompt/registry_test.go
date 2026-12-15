package prompt

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestLoadFromDirAndList(t *testing.T) {
	reg, err := LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	metas := reg.List()
	if len(metas) != 6 {
		t.Fatalf("List() len = %d, want 6", len(metas))
	}

	wantIDs := []string{
		TemplateIDAramChat,
		TemplateIDAugmentPick,
		TemplateIDChampionGuide,
		TemplateIDInputGuard,
		TemplateIDSystemExpert,
		TemplateIDQueryOptimizer,
	}
	for i, want := range wantIDs {
		if metas[i].ID != want {
			t.Errorf("metas[%d].ID = %q, want %q", i, metas[i].ID, want)
		}
	}
}

func TestFormatChampionGuide(t *testing.T) {
	reg, err := LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	ctx := context.Background()
	msgs, err := reg.FormatChampionGuide(ctx, ChampionGuideInput{
		Champion:  "卡莎",
		Band:      "五杀摇滚",
		EnemyComp: "多前排坦克",
		History: []*schema.Message{
			schema.UserMessage("我喜欢玩特效流"),
			schema.AssistantMessage("收到，将重点覆盖特效流高胜率方案。", nil),
		},
	})
	if err != nil {
		t.Fatalf("FormatChampionGuide failed: %v", err)
	}

	// system + 2 history + user = 4 messages
	if len(msgs) != 4 {
		t.Fatalf("len(msgs) = %d, want 4", len(msgs))
	}
	if msgs[0].Role != schema.System {
		t.Errorf("msgs[0].Role = %q, want system", msgs[0].Role)
	}
	if !strings.Contains(msgs[0].Content, "海克斯大乱斗 4.0") {
		t.Error("system prompt should inherit lol_aram_expert rules")
	}

	userMsg := msgs[3].Content
	for _, substr := range []string{"卡莎", "五杀摇滚", "多前排坦克", `"priority_augments"`, `"augment_combos"`, `"high_winrate"`, `"fun_build"`} {
		if !strings.Contains(userMsg, substr) {
			t.Errorf("rendered user message missing %q", substr)
		}
	}
	if strings.Contains(userMsg, "<no value>") {
		t.Error("rendered user message must not contain <no value>")
	}
}

func TestFormatChampionGuideMissingRequired(t *testing.T) {
	reg, err := LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	_, err = reg.FormatChampionGuide(context.Background(), ChampionGuideInput{})
	if err == nil {
		t.Fatal("expected error when required variable 'champion' is missing, got nil")
	}
}

func TestFormatAugmentPick(t *testing.T) {
	reg, err := LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	msgs, err := reg.FormatAugmentPick(context.Background(), AugmentPickInput{
		Champion:        "厄加特",
		Tier:            "黄金",
		Options:         []string{"装甲冲击", "台风", "老练狙神"},
		CurrentAugments: []string{"钢化你心"},
		CurrentItems:    []string{"心之钢"},
	})
	if err != nil {
		t.Fatalf("FormatAugmentPick failed: %v", err)
	}

	if len(msgs) != 2 {
		t.Fatalf("len(msgs) = %d, want 2", len(msgs))
	}
	userMsg := msgs[1].Content
	for _, substr := range []string{"厄加特", "黄金", "装甲冲击 / 台风 / 老练狙神", "钢化你心", "心之钢", `"best_pick"`, `"should_reroll"`} {
		if !strings.Contains(userMsg, substr) {
			t.Errorf("rendered augment pick message missing %q", substr)
		}
	}
}

func TestParseJSONOutputs(t *testing.T) {
	rawGuide := "```json\n" + `{
		"champion_name": "虚空之女·卡莎",
		"tier": "T1",
		"summary": "高频攻击特效与技能联动上限极高",
		"priority_augments": {
			"prismatic": [{"name": "秘术冲拳", "priority": "S", "reason": "平A刷全技能CD"}],
			"gold": [{"name": "台风", "priority": "S", "reason": "多目标叠电浆"}],
			"silver": [{"name": "翻倍时间", "priority": "A", "reason": "法力与额外法伤"}]
		},
		"augment_combos": [
			{"combo_name": "秘术无限技能流", "augments": ["秘术冲拳", "虚幻武器"], "synergy_mechanism": "普攻减CD叠加技能触发攻击特效，快速引爆电浆", "recommended_items": ["海妖杀手", "卢安娜的飓风"]}
		],
		"builds": {
			"high_winrate": {"name": "海妖特效流", "starter_items": ["守护者之刃"], "boots": "攻速鞋", "core_items": ["海妖杀手", "鬼索的狂暴之刃", "纳什之牙"], "situational_items": []},
			"fun_build": {"name": "无限W炮台流", "required_augments": ["虚幻武器"], "core_items": ["魔宗", "卢登的伙伴"], "how_to_play": "远距离无限进化W秒人", "risk": "怕强开"}
		},
		"uncertain_notes": []
	}` + "\n```"

	guide, err := ParseJSON[ChampionGuideOutput](rawGuide)
	if err != nil {
		t.Fatalf("ParseJSON[ChampionGuideOutput] failed: %v", err)
	}
	if guide.ChampionName != "虚空之女·卡莎" || guide.Tier != "T1" || len(guide.AugmentCombos) != 1 || guide.Builds.FunBuild.Name != "无限W炮台流" {
		t.Errorf("unexpected parsed guide: %+v", guide)
	}

	rawPick := `{
		"champion_name": "无畏战车·厄加特",
		"tier": "黄金",
		"best_pick": "装甲冲击",
		"ranking": ["装甲冲击", "台风", "老练狙神"],
		"one_line_verdict": "无脑拿装甲冲击，开关W高频触发护甲爆发",
		"should_reroll": false,
		"reroll_reason": "",
		"options_analysis": [
			{"name": "装甲冲击", "score": 10, "verdict": "必拿", "reason": "无CD机制极度契合厄加特高频普攻与护甲装"}
		],
		"next_items": [{"item": "千变者贾修", "reason": "叠高护甲同时提供团战坦度"}],
		"pivot_to_fun_build": false,
		"fun_build_hint": "",
		"uncertain_notes": []
	}`

	pick, err := ParseJSON[AugmentPickOutput](rawPick)
	if err != nil {
		t.Fatalf("ParseJSON[AugmentPickOutput] failed: %v", err)
	}
	if pick.BestPick != "装甲冲击" || pick.ShouldReroll || len(pick.NextItems) != 1 {
		t.Errorf("unexpected parsed pick: %+v", pick)
	}
}
