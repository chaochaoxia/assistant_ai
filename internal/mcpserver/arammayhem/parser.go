package arammayhem

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
)

var (
	reScriptStyleSVG = regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>|<svg.*?</svg>`)
	reHTMLTag        = regexp.MustCompile(`<[^>]+>`)
	reBRTag          = regexp.MustCompile(`(?i)<br\s*/?>`)
	reRiotXMLTag     = regexp.MustCompile(`</?[a-zA-Z][a-zA-Z0-9_-]*(?:\s+[^>]*)?/?>`)
	reStatTag        = regexp.MustCompile(`\[/?stat(?::[^\]]+)?\]`)
	reJSONLD         = regexp.MustCompile(`(?s)<script[^>]*type="application/ld\+json"[^>]*>(.*?)</script>`)
	rePickRate       = regexp.MustCompile(`登场率\s*\|?\s*([0-9]+(?:\.[0-9]+)?%)`)
	reWinRate        = regexp.MustCompile(`胜率\s*\|?\s*([0-9]+(?:\.[0-9]+)?%)`)
	reRank           = regexp.MustCompile(`梯队\s*\|?\s*[A-Z][+\-]?\s*\|?\s*(#[0-9]+)`)
	reDataDate       = regexp.MustCompile(`数据日期\s*:?\s*\|?\s*([0-9]{4}-[0-9]{2}-[0-9]{2})`)
	reAugmentCard    = regexp.MustCompile(`\[IMG:([^\]]+)\]\s*\|\s*([^\|]+?)\s*\|\s*([A-Z][+\-]?\s*·\s*#[0-9]+)(?:\s*\|\s*总榜[^\|]+)?(?:\s*\|\s*登场率:\s*\|\s*([0-9.]+%))?`)
	reImgAlt         = regexp.MustCompile(`<img[^>]*alt="([^"]+)"[^>]*>`)
)

// CleanMarkup 清理 arammayhem.com / Riot 客户端原始富文本标签（如 [stat:cc]...[/stat]、<shield>...</shield>、<magicDamage>、<br> 等）。
func CleanMarkup(s string) string {
	s = reStatTag.ReplaceAllString(s, "")
	s = reBRTag.ReplaceAllString(s, "\n")
	s = reRiotXMLTag.ReplaceAllString(s, "")
	return strings.TrimSpace(html.UnescapeString(s))
}

// ParseChampionBuildHTML 从 /zh-cn/build/{slug}/ 页面提取胜率、登场率、分位阶海克斯推荐及 JSON-LD 推荐装备列表。
func ParseChampionBuildHTML(rawHTML string, base *ChampionBuildResult, augDescByName map[string]string) {
	if base == nil || rawHTML == "" {
		return
	}

	// 1. 提取 JSON-LD 中的 ItemList 装备推荐（出门装/鞋子/核心出装/其他成装）
	base.RecommendedItems = extractJSONLDItems(rawHTML)

	// 2. 提取头部基础指标（胜率、登场率、排名、数据日期）
	if idx := strings.Index(rawHTML, "海克斯大乱斗出装</h"); idx != -1 {
		end := idx + 8000
		if end > len(rawHTML) {
			end = len(rawHTML)
		}
		headerText := htmlToPipeText(rawHTML[idx:end])
		if m := reWinRate.FindStringSubmatch(headerText); len(m) > 1 && base.WinRate == "" {
			base.WinRate = m[1]
		}
		if m := rePickRate.FindStringSubmatch(headerText); len(m) > 1 {
			base.PickRate = m[1]
		}
		if m := reRank.FindStringSubmatch(headerText); len(m) > 1 {
			base.Rank = m[1]
		}
		if m := reDataDate.FindStringSubmatch(headerText); len(m) > 1 {
			base.DataDate = m[1]
		}
	}

	// 3. 提取 棱彩 / 金色 / 银色 强化符文区块
	base.PrismaticAugments = parseAugmentTierSection(rawHTML, "棱彩强化符文", "金色强化符文", augDescByName)
	base.GoldAugments = parseAugmentTierSection(rawHTML, "金色强化符文", "银色强化符文", augDescByName)
	base.SilverAugments = parseAugmentTierSection(rawHTML, "银色强化符文", "海克斯大乱斗出装与强化", augDescByName)
}

func extractJSONLDItems(rawHTML string) []string {
	matches := reJSONLD.FindAllStringSubmatch(rawHTML, -1)
	seen := make(map[string]struct{})
	var items []string

	for _, m := range matches {
		payload := strings.TrimSpace(m[1])
		if !strings.Contains(payload, "ItemList") || !strings.Contains(payload, "/items/") {
			continue
		}
		var doc struct {
			ItemListElement []struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"itemListElement"`
		}
		if err := json.Unmarshal([]byte(payload), &doc); err != nil {
			continue
		}
		for _, el := range doc.ItemListElement {
			name := strings.TrimSpace(el.Name)
			if name == "" || !strings.Contains(el.URL, "/items/") {
				continue
			}
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				items = append(items, name)
			}
		}
	}
	return items
}

func parseAugmentTierSection(rawHTML, startMarker, endMarker string, descByName map[string]string) []RankedAugment {
	startIdx := strings.Index(rawHTML, startMarker)
	if startIdx == -1 {
		return nil
	}
	sub := rawHTML[startIdx:]
	if endMarker != "" {
		if endIdx := strings.Index(sub, endMarker); endIdx > 0 {
			sub = sub[:endIdx]
		}
	}
	if len(sub) > 35000 {
		sub = sub[:35000]
	}

	pipeText := htmlToPipeText(sub)
	matches := reAugmentCard.FindAllStringSubmatch(pipeText, 8)
	out := make([]RankedAugment, 0, len(matches))
	seen := make(map[string]struct{})

	for _, m := range matches {
		name := strings.TrimSpace(m[2])
		if name == "" {
			name = strings.TrimSpace(m[1])
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}

		tierRank := strings.TrimSpace(m[3])
		tier, rank := splitTierRank(tierRank)
		pickRate := ""
		if len(m) > 4 {
			pickRate = strings.TrimSpace(m[4])
		}
		out = append(out, RankedAugment{
			Name:        name,
			Tier:        tier,
			Rank:        rank,
			PickRate:    pickRate,
			Description: descByName[name],
		})
	}
	return out
}

func splitTierRank(s string) (string, string) {
	parts := strings.Split(s, "·")
	if len(parts) == 2 {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	return strings.TrimSpace(s), ""
}

func htmlToPipeText(seg string) string {
	seg = reScriptStyleSVG.ReplaceAllString(seg, "")
	seg = reImgAlt.ReplaceAllString(seg, " [IMG:$1] ")
	seg = reHTMLTag.ReplaceAllString(seg, " | ")
	seg = html.UnescapeString(seg)
	parts := strings.Split(seg, "|")
	var cleaned []string
	for _, p := range parts {
		t := strings.Join(strings.Fields(p), " ")
		if t != "" {
			cleaned = append(cleaned, t)
		}
	}
	return strings.Join(cleaned, " | ")
}
