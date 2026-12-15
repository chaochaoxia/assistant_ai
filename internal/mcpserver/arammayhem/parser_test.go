package arammayhem

import (
	"testing"
)

func TestCleanMarkup(t *testing.T) {
	in := `每当你[stat:cc]定身[/stat]或[stat:cc]缚地[/stat]一个敌人时，获得<shield>65%最大生命值护盾</shield><br/>并造成<magicDamage>120点魔法伤害</magicDamage>。`
	want := "每当你定身或缚地一个敌人时，获得65%最大生命值护盾\n并造成120点魔法伤害。"
	if got := CleanMarkup(in); got != want {
		t.Errorf("CleanMarkup = %q, want %q", got, want)
	}
}

func TestParseChampionBuildHTML(t *testing.T) {
	sample := `
	<script type="application/ld+json">
	{"@type":"ItemList","itemListElement":[
		{"@type":"ListItem","position":1,"name":"海妖杀手","url":"https://arammayhem.com/zh-cn/items/kraken_slayer/"},
		{"@type":"ListItem","position":2,"name":"纳什之牙","url":"https://arammayhem.com/zh-cn/items/nashors_tooth/"}
	]}
	</script>
	<h2>虚空之女 海克斯大乱斗出装</h2>
	<div>胜率 <span>48.33%</span> 登场率 <span>13.61%</span> 梯队 <span>A</span> <span>#41</span> 数据日期 <span>2026-12-13</span></div>
	<h3>棱彩强化符文</h3>
	<div><img alt="尤里卡"><span>尤里卡</span><span>S- · #5</span><span>总榜 S · #13</span><span>登场率:</span><span>10.48%</span></div>
	<h3>金色强化符文</h3>
	<div><img alt="虚幻武器"><span>虚幻武器</span><span>S- · #10</span><span>总榜 S- · #17</span><span>登场率:</span><span>20.62%</span></div>
	<h3>银色强化符文</h3>
	<div><img alt="狂热者"><span>狂热者</span><span>S- · #5</span><span>总榜 A+ · #31</span><span>登场率:</span><span>9.59%</span></div>
	<h2>海克斯大乱斗出装与强化</h2>
	`

	res := &ChampionBuildResult{ChampionID: "Kaisa", ChampionName: "虚空之女", Title: "卡莎"}
	ParseChampionBuildHTML(sample, res, map[string]string{
		"尤里卡":  "将法强转化为技能急速",
		"虚幻武器": "技能可触发攻击特效",
	})

	if res.WinRate != "48.33%" || res.PickRate != "13.61%" || res.Rank != "#41" || res.DataDate != "2026-12-13" {
		t.Errorf("unexpected header metrics: %+v", res)
	}
	if len(res.RecommendedItems) != 2 || res.RecommendedItems[0] != "海妖杀手" {
		t.Errorf("unexpected items: %+v", res.RecommendedItems)
	}
	if len(res.PrismaticAugments) != 1 || res.PrismaticAugments[0].Name != "尤里卡" || res.PrismaticAugments[0].Description == "" {
		t.Errorf("unexpected prismatic augments: %+v", res.PrismaticAugments)
	}
	if len(res.GoldAugments) != 1 || res.GoldAugments[0].Name != "虚幻武器" {
		t.Errorf("unexpected gold augments: %+v", res.GoldAugments)
	}
	if len(res.SilverAugments) != 1 || res.SilverAugments[0].Name != "狂热者" {
		t.Errorf("unexpected silver augments: %+v", res.SilverAugments)
	}
}
