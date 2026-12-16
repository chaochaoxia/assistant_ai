package model

import (
	"encoding/json"
	"strings"
	"time"
)

// SeasonMechanicOption 描述当前大版本专属机制的单个可选项（如 4.0 的乐队、未来 5.0 的新机制等）。
type SeasonMechanicOption struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
}

// SeasonProfileRow 为 season_profiles 表的 GORM 持久化结构。
type SeasonProfileRow struct {
	Version         string          `gorm:"type:varchar(32);primaryKey" json:"version"`
	SeasonName      string          `gorm:"type:varchar(64);not null;default:''" json:"season_name"`
	AppTitle        string          `gorm:"type:varchar(128);not null" json:"app_title"`
	ChatTitle       string          `gorm:"type:varchar(128);not null;default:''" json:"chat_title"`
	MechanicLabel   string          `gorm:"type:varchar(64);not null;default:''" json:"mechanic_label"`
	MechanicDesc    string          `gorm:"type:text;not null;default:''" json:"mechanic_desc"`
	MechanicOptions json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"mechanic_options"`
	MechanicAliases json.RawMessage `gorm:"type:jsonb;not null;default:'{}'" json:"mechanic_aliases"`
	RemovedAugments json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"removed_augments"`
	ExtraRules      string          `gorm:"type:text;not null;default:''" json:"extra_rules"`
	QuickPrompts    json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"quick_prompts"`
	IsActive        bool            `gorm:"not null;default:false" json:"is_active"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

func (SeasonProfileRow) TableName() string {
	return "season_profiles"
}

// SeasonProfile 为前后端共享的大赛季版本配置视图（强类型 JSON 字段）。
type SeasonProfile struct {
	Version         string                 `json:"version"`
	SeasonName      string                 `json:"season_name"`
	AppTitle        string                 `json:"app_title"`
	ChatTitle       string                 `json:"chat_title"`
	MechanicLabel   string                 `json:"mechanic_label"`
	MechanicDesc    string                 `json:"mechanic_desc"`
	MechanicOptions []SeasonMechanicOption `json:"mechanic_options"`
	MechanicAliases map[string]string      `json:"mechanic_aliases"`
	RemovedAugments []string               `json:"removed_augments"`
	ExtraRules      string                 `json:"extra_rules"`
	QuickPrompts    []string               `json:"quick_prompts"`
	IsActive        bool                   `json:"is_active"`
	UpdatedAt       time.Time              `json:"updated_at,omitempty"`
}

// Label 返回带赛季副标题的完整展示标识（如 "4.0（音乐季）"，副标题为空时返回 "5.0"）。
func (p SeasonProfile) Label() string {
	v := strings.TrimSpace(p.Version)
	if v == "" {
		v = "4.0"
	}
	name := strings.TrimSpace(p.SeasonName)
	if name == "" {
		return v
	}
	return v + "（" + name + "）"
}

// DefaultSeasonProfile 返回内置的 4.0（音乐季）兜底配置，保证未执行迁移或离线单测时平滑运行。
func DefaultSeasonProfile() SeasonProfile {
	return SeasonProfile{
		Version:       "4.0",
		SeasonName:    "音乐季",
		AppTitle:      "海克斯大乱斗 4.0 AI 攻略助手",
		ChatTitle:     "海克斯大乱斗 4.0 实战对话助手",
		MechanicLabel: "4.0 乐队机制",
		MechanicDesc:  "八大音乐乐队全局机制",
		MechanicOptions: []SeasonMechanicOption{
			{Name: "K/DA", Desc: "抢卡与高频刷新乐队"},
			{Name: "真实伤害", Desc: "锻造器与属性成长乐队"},
			{Name: "五杀摇滚", Desc: "单技能极效强化乐队"},
			{Name: "命令行", Desc: "海克斯升阶与质变乐队"},
			{Name: "太空律动", Desc: "开局经济与滚雪球乐队"},
			{Name: "心之钢", Desc: "心之钢贴纸叠层乐队"},
			{Name: "咖啡甜心", Desc: "血包续航与移速乐队"},
			{Name: "小蜜蜂", Desc: "蜂蜜召唤与弹射乐队"},
		},
		MechanicAliases: map[string]string{
			"kda":   "K/DA",
			"k/da":  "K/DA",
			"五杀":    "五杀摇滚",
			"真伤":    "真实伤害",
			"蜜蜂":    "小蜜蜂",
			"心之钢乐队": "心之钢",
		},
		RemovedAugments: []string{"暴击飞弹", "位面转移", "空投熊", "大招工具人"},
		ExtraRules:      "",
		QuickPrompts: []string{
			"当前最新版本 S 级胜率最高的前 5 名英雄是谁？",
			"卡莎拿到秘术冲拳后，海克斯联动和核心装备怎么出？",
			"厄加特拿到黄金海克斯「装甲冲击」怎么转纯护甲核弹流？",
			"当前版本有哪些已经移除的旧海克斯要注意避坑？",
		},
		IsActive: true,
	}
}

// ToProfile 将数据库行转换为强类型 SeasonProfile。
func (r SeasonProfileRow) ToProfile() SeasonProfile {
	p := SeasonProfile{
		Version:         strings.TrimSpace(r.Version),
		SeasonName:      strings.TrimSpace(r.SeasonName),
		AppTitle:        strings.TrimSpace(r.AppTitle),
		ChatTitle:       strings.TrimSpace(r.ChatTitle),
		MechanicLabel:   strings.TrimSpace(r.MechanicLabel),
		MechanicDesc:    strings.TrimSpace(r.MechanicDesc),
		MechanicOptions: []SeasonMechanicOption{},
		MechanicAliases: map[string]string{},
		RemovedAugments: []string{},
		ExtraRules:      strings.TrimSpace(r.ExtraRules),
		QuickPrompts:    []string{},
		IsActive:        r.IsActive,
		UpdatedAt:       r.UpdatedAt,
	}
	if len(r.MechanicOptions) > 0 {
		_ = json.Unmarshal(r.MechanicOptions, &p.MechanicOptions)
	}
	if len(r.MechanicAliases) > 0 {
		_ = json.Unmarshal(r.MechanicAliases, &p.MechanicAliases)
	}
	if len(r.RemovedAugments) > 0 {
		_ = json.Unmarshal(r.RemovedAugments, &p.RemovedAugments)
	}
	if len(r.QuickPrompts) > 0 {
		_ = json.Unmarshal(r.QuickPrompts, &p.QuickPrompts)
	}
	if p.AppTitle == "" {
		p.AppTitle = "海克斯大乱斗 " + p.Version + " AI 攻略助手"
	}
	if p.ChatTitle == "" {
		p.ChatTitle = "海克斯大乱斗 " + p.Version + " 实战对话助手"
	}
	return p
}

// ToRow 将强类型 SeasonProfile 编码为数据库存储行。
func (p SeasonProfile) ToRow() SeasonProfileRow {
	opts := p.MechanicOptions
	if opts == nil {
		opts = []SeasonMechanicOption{}
	}
	aliases := p.MechanicAliases
	if aliases == nil {
		aliases = map[string]string{}
	}
	removed := p.RemovedAugments
	if removed == nil {
		removed = []string{}
	}
	prompts := p.QuickPrompts
	if prompts == nil {
		prompts = []string{}
	}
	optsJSON, _ := json.Marshal(opts)
	aliasesJSON, _ := json.Marshal(aliases)
	removedJSON, _ := json.Marshal(removed)
	promptsJSON, _ := json.Marshal(prompts)

	appTitle := strings.TrimSpace(p.AppTitle)
	if appTitle == "" {
		appTitle = "海克斯大乱斗 " + strings.TrimSpace(p.Version) + " AI 攻略助手"
	}
	chatTitle := strings.TrimSpace(p.ChatTitle)
	if chatTitle == "" {
		chatTitle = "海克斯大乱斗 " + strings.TrimSpace(p.Version) + " 实战对话助手"
	}

	return SeasonProfileRow{
		Version:         strings.TrimSpace(p.Version),
		SeasonName:      strings.TrimSpace(p.SeasonName),
		AppTitle:        appTitle,
		ChatTitle:       chatTitle,
		MechanicLabel:   strings.TrimSpace(p.MechanicLabel),
		MechanicDesc:    strings.TrimSpace(p.MechanicDesc),
		MechanicOptions: optsJSON,
		MechanicAliases: aliasesJSON,
		RemovedAugments: removedJSON,
		ExtraRules:      strings.TrimSpace(p.ExtraRules),
		QuickPrompts:    promptsJSON,
		IsActive:        p.IsActive,
	}
}
