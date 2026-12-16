package prompt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// Template ID 常量，对应 prompts/ 目录中的模板 id 字段。
const (
	TemplateIDSystemExpert   = "lol_aram_expert"
	TemplateIDChampionGuide  = "champion_guide"
	TemplateIDAugmentPick    = "augment_pick"
	TemplateIDAramChat       = "aram_chat"
	TemplateIDInputGuard     = "input_guard"
	TemplateIDQueryOptimizer = "query_optimizer"
)

// TemplateSpec 对应 prompts/*.yaml 的文件定义。
type TemplateSpec struct {
	ID            string         `yaml:"id"`
	Name          string         `yaml:"name"`
	Version       string         `yaml:"version"`
	Description   string         `yaml:"description"`
	Format        string         `yaml:"format"`
	IncludeSystem string         `yaml:"include_system"`
	OutputFormat  string         `yaml:"output_format"`
	Variables     []VariableSpec `yaml:"variables"`
	Messages      []MessageSpec  `yaml:"messages"`
}

// VariableSpec 描述模板支持的变量及校验信息。
type VariableSpec struct {
	Name        string `yaml:"name"`
	Required    bool   `yaml:"required"`
	Default     string `yaml:"default"`
	Description string `yaml:"description"`
}

// MessageSpec 描述一条消息模板（system / user / assistant / placeholder）。
type MessageSpec struct {
	Role     string `yaml:"role"`
	Content  string `yaml:"content"`
	Key      string `yaml:"key"`      // role == "placeholder" 时生效
	Optional bool   `yaml:"optional"` // role == "placeholder" 时生效
}

// TemplateMeta 暴露给上层的模板只读元信息。
type TemplateMeta struct {
	ID           string
	Name         string
	Version      string
	Description  string
	OutputFormat string
	SourceFile   string
}

// ---------- 强类型输入参数 ----------

// ChampionGuideInput 单英雄完整攻略的强类型输入。
type ChampionGuideInput struct {
	Champion      string
	Band          string
	EnemyComp     string
	ReferenceData string
	History       []*schema.Message
}

// ToVars 转换为 Eino ChatTemplate 变量表。
func (in ChampionGuideInput) ToVars() map[string]any {
	vars := map[string]any{
		"champion":       in.Champion,
		"band":           in.Band,
		"enemy_comp":     in.EnemyComp,
		"reference_data": in.ReferenceData,
	}
	if len(in.History) > 0 {
		vars["history"] = in.History
	}
	return vars
}

// AugmentPickInput 局内海克斯三选一极速决策的强类型输入。
type AugmentPickInput struct {
	Champion        string
	Tier            string
	Options         []string
	HasImages       bool
	CurrentAugments []string
	CurrentItems    []string
	Band            string
	EnemyComp       string
	ReferenceData   string
	History         []*schema.Message
}

// ToVars 转换为 Eino ChatTemplate 变量表。
func (in AugmentPickInput) ToVars() map[string]any {
	hasImages := ""
	if in.HasImages {
		hasImages = "true"
	}
	vars := map[string]any{
		"champion":         in.Champion,
		"tier":             in.Tier,
		"options":          strings.Join(in.Options, " / "),
		"has_images":       hasImages,
		"current_augments": strings.Join(in.CurrentAugments, "、"),
		"current_items":    strings.Join(in.CurrentItems, "、"),
		"band":             in.Band,
		"enemy_comp":       in.EnemyComp,
		"reference_data":   in.ReferenceData,
	}
	if len(in.History) > 0 {
		vars["history"] = in.History
	}
	return vars
}

// AramChatInput 多轮自由对话的强类型输入。
type AramChatInput struct {
	Message       string
	Champion      string
	Band          string
	EnemyComp     string
	ReferenceData string
	History       []*schema.Message
}

// ToVars 转换为 Eino ChatTemplate 变量表。
func (in AramChatInput) ToVars() map[string]any {
	vars := map[string]any{
		"message":        in.Message,
		"champion":       in.Champion,
		"band":           in.Band,
		"enemy_comp":     in.EnemyComp,
		"reference_data": in.ReferenceData,
	}
	if len(in.History) > 0 {
		vars["history"] = in.History
	}
	return vars
}

// InputGuardInput 前置拦截器1（安全+相关性）输入。
type InputGuardInput struct {
	UserInput   string
	Scene       string
	ContextHint string
}

func (in InputGuardInput) ToVars() map[string]any {
	return map[string]any{
		"user_input":   in.UserInput,
		"scene":        in.Scene,
		"context_hint": in.ContextHint,
	}
}

// InputGuardOutput 前置拦截器1 JSON 输出。
type InputGuardOutput struct {
	Allowed  bool   `json:"allowed"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

// QueryOptimizerInput 前置拦截器2（词典+语义优化）输入。
type QueryOptimizerInput struct {
	Scene           string
	RawQuery        string
	Champion        string
	Tier            string
	Options         []string
	CurrentAugments []string
	CurrentItems    []string
	Band            string
	EnemyComp       string
	ContextHint     string
}

func (in QueryOptimizerInput) ToVars() map[string]any {
	return map[string]any{
		"scene":            in.Scene,
		"raw_query":        in.RawQuery,
		"champion":         in.Champion,
		"tier":             in.Tier,
		"options":          strings.Join(in.Options, " / "),
		"current_augments": strings.Join(in.CurrentAugments, "、"),
		"current_items":    strings.Join(in.CurrentItems, "、"),
		"band":             in.Band,
		"enemy_comp":       in.EnemyComp,
		"context_hint":     in.ContextHint,
	}
}

// QueryOptimizerOutput 前置拦截器2 JSON 输出。
type QueryOptimizerOutput struct {
	OptimizedQuery  string   `json:"optimized_query"`
	Champion        string   `json:"champion"`
	Tier            string   `json:"tier"`
	Options         []string `json:"options"`
	CurrentAugments []string `json:"current_augments"`
	CurrentItems    []string `json:"current_items"`
	Band            string   `json:"band"`
	EnemyComp       string   `json:"enemy_comp"`
}

// ---------- 结构化 JSON 输出模型 ----------

// ChampionGuideOutput 对应 champion_guide 模板的结构化 JSON 输出（聚焦：海克斯优先级、海克斯联动、出装路线）。
type ChampionGuideOutput struct {
	ChampionName     string               `json:"champion_name"`
	Tier             string               `json:"tier"`
	Summary          string               `json:"summary"`
	PriorityAugments PriorityAugmentTiers `json:"priority_augments"`
	AugmentCombos    []AugmentCombo       `json:"augment_combos"`
	Builds           ChampionBuilds       `json:"builds"`
	UncertainNotes   []string             `json:"uncertain_notes"`
}

type PriorityAugmentTiers struct {
	Prismatic []PriorityAugment `json:"prismatic"`
	Gold      []PriorityAugment `json:"gold"`
	Silver    []PriorityAugment `json:"silver"`
}

// UnmarshalJSON 兼容模型偶发把 priority_augments 输出成数组（按 tier/rarity 分组或扁平列表）的情况。
func (p *PriorityAugmentTiers) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	type rawTiers struct {
		Prismatic []PriorityAugment `json:"prismatic"`
		Gold      []PriorityAugment `json:"gold"`
		Silver    []PriorityAugment `json:"silver"`
	}

	if trimmed[0] == '{' {
		var obj rawTiers
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return err
		}
		p.Prismatic = obj.Prismatic
		p.Gold = obj.Gold
		p.Silver = obj.Silver
		return nil
	}

	if trimmed[0] == '[' {
		var elems []json.RawMessage
		if err := json.Unmarshal(trimmed, &elems); err != nil {
			return err
		}
		for _, el := range elems {
			var group struct {
				Tier     string            `json:"tier"`
				Rarity   string            `json:"rarity"`
				Name     string            `json:"name"`
				Priority string            `json:"priority"`
				Reason   string            `json:"reason"`
				Augments []PriorityAugment `json:"augments"`
				Items    []PriorityAugment `json:"items"`
			}
			if err := json.Unmarshal(el, &group); err != nil {
				continue
			}
			bucket := strings.ToLower(strings.TrimSpace(group.Tier))
			if bucket == "" {
				bucket = strings.ToLower(strings.TrimSpace(group.Rarity))
			}

			var list []PriorityAugment
			if len(group.Augments) > 0 {
				list = group.Augments
			} else if len(group.Items) > 0 {
				list = group.Items
			} else if strings.TrimSpace(group.Name) != "" {
				list = []PriorityAugment{{
					Name:     group.Name,
					Priority: group.Priority,
					Reason:   group.Reason,
				}}
			}
			if len(list) == 0 {
				continue
			}
			switch {
			case strings.Contains(bucket, "prismatic") || strings.Contains(bucket, "棱彩"):
				p.Prismatic = append(p.Prismatic, list...)
			case strings.Contains(bucket, "gold") || strings.Contains(bucket, "黄金") || strings.Contains(bucket, "金"):
				p.Gold = append(p.Gold, list...)
			default:
				p.Silver = append(p.Silver, list...)
			}
		}
		return nil
	}
	return fmt.Errorf("unexpected json token for priority_augments")
}

type PriorityAugment struct {
	Name     string `json:"name"`
	Priority string `json:"priority"`
	Reason   string `json:"reason"`
}

type AugmentCombo struct {
	ComboName        string   `json:"combo_name"`
	Augments         []string `json:"augments"`
	SynergyMechanism string   `json:"synergy_mechanism"`
	RecommendedItems []string `json:"recommended_items"`
}

type ChampionBuilds struct {
	HighWinrate HighWinrateBuild `json:"high_winrate"`
	FunBuild    FunBuild         `json:"fun_build"`
}

// UnmarshalJSON 兼容模型偶发把 builds 输出成数组（[{...高胜率...}, {...整活...}] 或 [{"high_winrate":...}, {"fun_build":...}]）的情况。
func (b *ChampionBuilds) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	type rawBuilds struct {
		HighWinrate HighWinrateBuild `json:"high_winrate"`
		FunBuild    FunBuild         `json:"fun_build"`
	}

	if trimmed[0] == '{' {
		var obj rawBuilds
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return err
		}
		b.HighWinrate = obj.HighWinrate
		b.FunBuild = obj.FunBuild
		return nil
	}

	if trimmed[0] == '[' {
		var elems []json.RawMessage
		if err := json.Unmarshal(trimmed, &elems); err != nil {
			return err
		}
		for _, el := range elems {
			var probe map[string]json.RawMessage
			if err := json.Unmarshal(el, &probe); err != nil {
				continue
			}
			// 情况 A：数组元素是包装对象 {"high_winrate": {...}} 或 {"fun_build": {...}}
			if hwRaw, ok := probe["high_winrate"]; ok {
				var hw HighWinrateBuild
				if json.Unmarshal(hwRaw, &hw) == nil {
					b.HighWinrate = hw
				}
			}
			if fbRaw, ok := probe["fun_build"]; ok {
				var fb FunBuild
				if json.Unmarshal(fbRaw, &fb) == nil {
					b.FunBuild = fb
				}
			}
			if _, ok1 := probe["high_winrate"]; ok1 {
				continue
			}
			if _, ok2 := probe["fun_build"]; ok2 {
				continue
			}

			// 情况 B：数组元素直接是两套出装对象（按特征字段或顺序归位到 high_winrate / fun_build）
			isFun := false
			if _, hasHow := probe["how_to_play"]; hasHow {
				isFun = true
			}
			if _, hasReq := probe["required_augments"]; hasReq {
				isFun = true
			}
			if _, hasRisk := probe["risk"]; hasRisk {
				isFun = true
			}
			if typeRaw, ok := probe["type"]; ok {
				lt := strings.ToLower(string(typeRaw))
				if strings.Contains(lt, "fun") || strings.Contains(lt, "整活") || strings.Contains(lt, "娱乐") {
					isFun = true
				}
			}

			if isFun || (b.HighWinrate.Name != "" && b.FunBuild.Name == "") {
				var fb FunBuild
				if json.Unmarshal(el, &fb) == nil {
					b.FunBuild = fb
				}
			} else {
				var hw HighWinrateBuild
				if json.Unmarshal(el, &hw) == nil {
					b.HighWinrate = hw
				}
			}
		}
		return nil
	}

	return fmt.Errorf("unexpected json token for builds")
}

type HighWinrateBuild struct {
	Name             string            `json:"name"`
	StarterItems     []string          `json:"starter_items"`
	Boots            string            `json:"boots"`
	CoreItems        []string          `json:"core_items"`
	SituationalItems []SituationalItem `json:"situational_items"`
}

// UnmarshalJSON 兼容模型把 boots 输出为数组或把 starter_items / core_items 输出为单个字符串的情况。
func (h *HighWinrateBuild) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name             string            `json:"name"`
		StarterItems     json.RawMessage   `json:"starter_items"`
		Boots            json.RawMessage   `json:"boots"`
		CoreItems        json.RawMessage   `json:"core_items"`
		SituationalItems []SituationalItem `json:"situational_items"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	h.Name = raw.Name
	h.StarterItems = unmarshalStringOrSlice(raw.StarterItems)
	h.Boots = strings.Join(unmarshalStringOrSlice(raw.Boots), " / ")
	h.CoreItems = unmarshalStringOrSlice(raw.CoreItems)
	h.SituationalItems = raw.SituationalItems
	return nil
}

type SituationalItem struct {
	Condition string   `json:"condition"`
	Items     []string `json:"items"`
	Reason    string   `json:"reason"`
}

func (s *SituationalItem) UnmarshalJSON(data []byte) error {
	var raw struct {
		Condition string          `json:"condition"`
		Items     json.RawMessage `json:"items"`
		Reason    string          `json:"reason"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.Condition = raw.Condition
	s.Items = unmarshalStringOrSlice(raw.Items)
	s.Reason = raw.Reason
	return nil
}

type FunBuild struct {
	Name             string   `json:"name"`
	RequiredAugments []string `json:"required_augments"`
	CoreItems        []string `json:"core_items"`
	HowToPlay        string   `json:"how_to_play"`
	Risk             string   `json:"risk"`
}

func (f *FunBuild) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name             string          `json:"name"`
		RequiredAugments json.RawMessage `json:"required_augments"`
		CoreItems        json.RawMessage `json:"core_items"`
		HowToPlay        string          `json:"how_to_play"`
		Risk             string          `json:"risk"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.Name = raw.Name
	f.RequiredAugments = unmarshalStringOrSlice(raw.RequiredAugments)
	f.CoreItems = unmarshalStringOrSlice(raw.CoreItems)
	f.HowToPlay = raw.HowToPlay
	f.Risk = raw.Risk
	return nil
}

// AugmentPickOutput 对应 augment_pick 模板的结构化 JSON 输出。
type AugmentPickOutput struct {
	ChampionName    string                `json:"champion_name"`
	Tier            string                `json:"tier"`
	BestPick        string                `json:"best_pick"`
	Ranking         []string              `json:"ranking"`
	OneLineVerdict  string                `json:"one_line_verdict"`
	ShouldReroll    bool                  `json:"should_reroll"`
	RerollReason    string                `json:"reroll_reason"`
	OptionsAnalysis []AugmentOptionReview `json:"options_analysis"`
	NextItems       []NextItemSuggestion  `json:"next_items"`
	PivotToFunBuild bool                  `json:"pivot_to_fun_build"`
	FunBuildHint    string                `json:"fun_build_hint"`
	UncertainNotes  []string              `json:"uncertain_notes"`
}

type AugmentOptionReview struct {
	Name    string `json:"name"`
	Score   int    `json:"score"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// UnmarshalJSON 兼容模型输出浮点分数（如 9.5）或字符串分数（如 "9"）。
func (a *AugmentOptionReview) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name    string          `json:"name"`
		Score   json.RawMessage `json:"score"`
		Verdict string          `json:"verdict"`
		Reason  string          `json:"reason"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.Name = raw.Name
	a.Score = unmarshalFlexibleInt(raw.Score)
	a.Verdict = raw.Verdict
	a.Reason = raw.Reason
	return nil
}

func unmarshalStringOrSlice(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '[' {
		var list []string
		if json.Unmarshal(trimmed, &list) == nil {
			return list
		}
	}
	var single string
	if json.Unmarshal(trimmed, &single) == nil && strings.TrimSpace(single) != "" {
		return []string{strings.TrimSpace(single)}
	}
	return nil
}

func unmarshalFlexibleInt(raw json.RawMessage) int {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	var iv int
	if json.Unmarshal(trimmed, &iv) == nil {
		return iv
	}
	var fv float64
	if json.Unmarshal(trimmed, &fv) == nil {
		return int(math.Round(fv))
	}
	var sv string
	if json.Unmarshal(trimmed, &sv) == nil {
		sv = strings.TrimSpace(sv)
		if f, err := strconv.ParseFloat(sv, 64); err == nil {
			return int(math.Round(f))
		}
	}
	return 0
}

type NextItemSuggestion struct {
	Item   string `json:"item"`
	Reason string `json:"reason"`
}

// Validatable 用于对解析出的结构化模型输出执行核心语义完整性校验，防止误解析内部片段返回空壳对象。
type Validatable interface {
	Validate() error
}

// Validate 校验单英雄攻略至少包含有效英雄名与核心海克斯/出装数据。
func (g *ChampionGuideOutput) Validate() error {
	if strings.TrimSpace(g.ChampionName) == "" {
		return fmt.Errorf("missing champion_name in champion guide output")
	}
	hasAugments := len(g.PriorityAugments.Prismatic) > 0 ||
		len(g.PriorityAugments.Gold) > 0 ||
		len(g.PriorityAugments.Silver) > 0
	hasBuild := strings.TrimSpace(g.Builds.HighWinrate.Name) != "" ||
		len(g.Builds.HighWinrate.CoreItems) > 0 ||
		len(g.AugmentCombos) > 0
	if !hasAugments && !hasBuild {
		return fmt.Errorf("empty champion guide payload (no priority_augments or builds)")
	}
	return nil
}

// Validate 校验海克斯三选一输出至少包含推荐首选。
func (p *AugmentPickOutput) Validate() error {
	if strings.TrimSpace(p.BestPick) == "" {
		return fmt.Errorf("missing best_pick in augment pick output")
	}
	return nil
}

func validateParsed[T any](out *T) error {
	if v, ok := any(out).(Validatable); ok {
		return v.Validate()
	}
	return nil
}

// ParseJSON 将模型返回的文本安全解析为强类型结构：
// 1. 兼容 ```json 代码块与前后多余文字；
// 2. 自动修复大模型长 JSON 输出偶发的语法瑕疵（如根对象提前闭合、尾逗号、字符串内裸换行等）；
// 3. 兼容模型外层多包一层 key（如 {"guide": {...}}）；
// 4. 强制执行核心字段语义校验（Validate），杜绝误抓内部子对象返回空壳数据（如 champion_name="" 且 tier="prismatic"）。
func ParseJSON[T any](raw string) (*T, error) {
	cleaned := extractJSONPayload(raw)

	tryUnmarshal := func(candidate string) (*T, error) {
		var out T
		if err := json.Unmarshal([]byte(candidate), &out); err != nil {
			return nil, err
		}
		if err := validateParsed(&out); err != nil {
			// 尝试解包单层包装对象（例如 {"champion_guide": {...}} 或 {"data": {...}}）
			if unwrapped, ok := unwrapSingleObject(candidate); ok {
				var inner T
				if uErr := json.Unmarshal(unwrapped, &inner); uErr == nil && validateParsed(&inner) == nil {
					return &inner, nil
				}
			}
			return nil, err
		}
		return &out, nil
	}

	if parsed, firstErr := tryUnmarshal(cleaned); firstErr == nil {
		return parsed, nil
	} else {
		// 二次修复：处理尾逗号、字符串内裸换行、根对象提前闭合（`}, "next_key":`）等常见模型 JSON 笔误
		repaired := repairModelJSON(cleaned)
		if parsed2, err2 := tryUnmarshal(repaired); err2 == nil {
			return parsed2, nil
		}

		// 兜底：若模型在合法主 JSON 对象后面又拼了一个 `, {...}`，仅当首个顶层对象通过语义校验时才采纳
		if firstObj, ok := extractFirstTopLevelObject(repaired); ok {
			if parsed3, err3 := tryUnmarshal(firstObj); err3 == nil {
				return parsed3, nil
			}
		}

		return nil, fmt.Errorf("parse model json output failed: %w", firstErr)
	}
}

func unwrapSingleObject(candidate string) ([]byte, bool) {
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal([]byte(candidate), &wrapper); err != nil || len(wrapper) != 1 {
		return nil, false
	}
	for _, val := range wrapper {
		trimmed := bytes.TrimSpace(val)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			return trimmed, true
		}
	}
	return nil, false
}

func extractJSONPayload(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx != -1 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end != -1 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start != -1 && end != -1 && end > start {
		return s[start : end+1]
	}
	return s
}

// repairModelJSON 对模型输出的近似合法 JSON 做无损语法修复。
func repairModelJSON(s string) string {
	// 1. 先修复字符串字面量内的裸换行符，同时跟踪花括号/中括号层级并去掉导致根对象提前闭合的多余 `}`
	var buf strings.Builder
	buf.Grow(len(s) + 16)

	inString := false
	escaped := false
	depth := 0

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inString {
			if escaped {
				buf.WriteByte(ch)
				escaped = false
				continue
			}
			if ch == '\\' {
				buf.WriteByte(ch)
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
				buf.WriteByte(ch)
				continue
			}
			if ch == '\n' {
				buf.WriteString(`\n`)
				continue
			}
			if ch == '\r' {
				continue
			}
			buf.WriteByte(ch)
			continue
		}

		switch ch {
		case '"':
			inString = true
			buf.WriteByte(ch)
		case '{':
			depth++
			buf.WriteByte(ch)
		case '}':
			if depth == 1 && nextNonSpaceStartsSiblingKey(s, i+1) {
				// 模型在根对象尚未结束前多打了一个 `}`（紧接着出现 `, "xxx":`），丢弃该多余闭合括号
				continue
			}
			if depth > 0 {
				depth--
				buf.WriteByte(ch)
			}
			// depth == 0 时的多余尾随 `}` 直接丢弃
		default:
			buf.WriteByte(ch)
		}
	}

	// 若修复后末尾缺少闭合 `}`，补齐
	for depth > 0 {
		buf.WriteByte('}')
		depth--
	}

	// 2. 移除对象或数组末尾多余的尾逗号（`, }` / `, ]`）
	return stripTrailingCommas(buf.String())
}

// nextNonSpaceStartsSiblingKey 检查位置 pos 之后的非空白字符是否为 `,` 且紧跟 `"key"`，用于识别根对象被提前闭合。
func nextNonSpaceStartsSiblingKey(s string, pos int) bool {
	j := pos
	for j < len(s) && isJSONSpace(s[j]) {
		j++
	}
	if j >= len(s) || s[j] != ',' {
		return false
	}
	j++
	for j < len(s) && isJSONSpace(s[j]) {
		j++
	}
	return j < len(s) && s[j] == '"'
}

func stripTrailingCommas(s string) string {
	var buf strings.Builder
	buf.Grow(len(s))
	inString := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inString {
			buf.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			buf.WriteByte(ch)
			continue
		}
		if ch == ',' {
			j := i + 1
			for j < len(s) && isJSONSpace(s[j]) {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				continue
			}
		}
		buf.WriteByte(ch)
	}
	return buf.String()
}

// extractFirstTopLevelObject 提取字符串中第一个花括号配平的完整顶层 JSON 对象（应对 `{...}, {...}` 场景）。
func extractFirstTopLevelObject(s string) (string, bool) {
	start := strings.IndexByte(s, '{')
	if start == -1 {
		return "", false
	}
	inString := false
	escaped := false
	depth := 0
	for i := start; i < len(s); i++ {
		ch := s[i]
		if inString {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
