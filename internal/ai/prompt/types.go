package prompt

import (
	"encoding/json"
	"fmt"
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

type HighWinrateBuild struct {
	Name             string            `json:"name"`
	StarterItems     []string          `json:"starter_items"`
	Boots            string            `json:"boots"`
	CoreItems        []string          `json:"core_items"`
	SituationalItems []SituationalItem `json:"situational_items"`
}

type SituationalItem struct {
	Condition string   `json:"condition"`
	Items     []string `json:"items"`
	Reason    string   `json:"reason"`
}

type FunBuild struct {
	Name             string   `json:"name"`
	RequiredAugments []string `json:"required_augments"`
	CoreItems        []string `json:"core_items"`
	HowToPlay        string   `json:"how_to_play"`
	Risk             string   `json:"risk"`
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

type NextItemSuggestion struct {
	Item   string `json:"item"`
	Reason string `json:"reason"`
}

// ParseJSON 将模型返回的文本安全解析为强类型结构，兼容模型偶发包裹的 ```json 代码块。
func ParseJSON[T any](raw string) (*T, error) {
	cleaned := extractJSONPayload(raw)
	var out T
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return nil, fmt.Errorf("parse model json output failed: %w", err)
	}
	return &out, nil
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
