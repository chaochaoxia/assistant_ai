package arammayhem

// ---------- 站点原始 JSON 结构（对应 arammayhem.com） ----------

type LocalizedText struct {
	EN   string `json:"en"`
	ZhCN string `json:"zh-CN"`
}

type ChampionIndexItem struct {
	ID         string        `json:"id"`
	ChampionID string        `json:"championId"`
	Name       LocalizedText `json:"name"`
	Title      LocalizedText `json:"title"`
	Tier       string        `json:"tier"`
	WinRate    string        `json:"winRate"`
	Icon       string        `json:"icon"`
}

type AugmentIndexItem struct {
	ID          string        `json:"id"`
	Name        LocalizedText `json:"name"`
	Rarity      string        `json:"rarity"` // prismatic | gold | silver
	Description LocalizedText `json:"description"`
	Icon        string        `json:"icon"`
}

type ItemIndexItem struct {
	ID   string        `json:"id"`
	Name LocalizedText `json:"name"`
	Icon string        `json:"icon"`
}

type IndexComboItem struct {
	ChampionID string        `json:"championId"`
	AugmentIDs []string      `json:"augmentIds"`
	Desc       LocalizedText `json:"desc"`
	Slug       string        `json:"slug"`
	Tier       string        `json:"tier"`
}

type SynergySetItem struct {
	ID          string        `json:"id"`
	Name        LocalizedText `json:"name"`
	Description LocalizedText `json:"description"`
	Augments    []string      `json:"augments"`
	Slug        string        `json:"slug"`
}

// SearchIndex 对应 https://arammayhem.com/search-index/zh-cn.json
type SearchIndex struct {
	Patch       string              `json:"patch"`
	Locale      string              `json:"locale"`
	Champions   []ChampionIndexItem `json:"champions"`
	Augments    []AugmentIndexItem  `json:"augments"`
	Items       []ItemIndexItem     `json:"items"`
	Combos      []IndexComboItem    `json:"combos"`
	SynergySets []SynergySetItem    `json:"synergySets"`
}

type ComboCard struct {
	ID                 int      `json:"id"`
	ChampionID         string   `json:"championId"`
	AugmentID          string   `json:"augmentId"`
	Description        string   `json:"description"`
	EnglishDescription string   `json:"englishDescription"`
	Slug               string   `json:"slug"`
	PublicSlug         string   `json:"publicSlug"`
	Source             string   `json:"source"`
	Tier               string   `json:"tier"`
	Types              []string `json:"types"`
	UpvoteCount        int      `json:"upvoteCount"`
}

// ComboIndexData 对应 https://arammayhem.com/zh-cn/combo-index-data.json
type ComboIndexData struct {
	SchemaVersion int               `json:"schemaVersion"`
	TotalCombos   int               `json:"totalCombos"`
	TypeLabels    map[string]string `json:"typeLabels"`
	Cards         []ComboCard       `json:"cards"`
}

// ---------- MCP 工具返回的结构化结果 ----------

type PatchResult struct {
	Patch          string `json:"patch"`
	TotalChampions int    `json:"total_champions"`
	TotalAugments  int    `json:"total_augments"`
	SourceURL      string `json:"source_url"`
}

type TierListEntry struct {
	Rank         int    `json:"rank"`
	ChampionID   string `json:"champion_id"`
	ChampionName string `json:"champion_name"`
	Title        string `json:"title"`
	Tier         string `json:"tier"`
	WinRate      string `json:"win_rate"`
}

type TierListResult struct {
	Patch     string          `json:"patch"`
	Total     int             `json:"total"`
	Items     []TierListEntry `json:"items"`
	SourceURL string          `json:"source_url"`
}

type RankedAugment struct {
	Name        string `json:"name"`
	Tier        string `json:"tier,omitempty"`
	Rank        string `json:"rank,omitempty"`
	PickRate    string `json:"pick_rate,omitempty"`
	Description string `json:"description,omitempty"`
}

type ChampionComboView struct {
	ChampionName string   `json:"champion_name"`
	ChampionID   string   `json:"champion_id"`
	Augments     []string `json:"augments"`
	Tier         string   `json:"tier,omitempty"`
	Types        []string `json:"types,omitempty"`
	Description  string   `json:"description"`
}

type ChampionBuildResult struct {
	Patch             string              `json:"patch"`
	DataDate          string              `json:"data_date,omitempty"`
	ChampionID        string              `json:"champion_id"`
	ChampionName      string              `json:"champion_name"`
	Title             string              `json:"title"`
	Tier              string              `json:"tier"`
	WinRate           string              `json:"win_rate"`
	PickRate          string              `json:"pick_rate,omitempty"`
	Rank              string              `json:"rank,omitempty"`
	PrismaticAugments []RankedAugment     `json:"prismatic_augments"`
	GoldAugments      []RankedAugment     `json:"gold_augments"`
	SilverAugments    []RankedAugment     `json:"silver_augments"`
	RecommendedItems  []string            `json:"recommended_items"`
	Combos            []ChampionComboView `json:"combos"`
	SourceURL         string              `json:"source_url"`
}

type ComboSearchResult struct {
	Patch     string              `json:"patch"`
	Total     int                 `json:"total"`
	Items     []ChampionComboView `json:"items"`
	SourceURL string              `json:"source_url"`
}

type AugmentDetailView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	EnglishName string `json:"english_name"`
	Rarity      string `json:"rarity"` // 棱彩 / 黄金 / 白银
	Description string `json:"description"`
}

type AugmentSearchResult struct {
	Patch     string              `json:"patch"`
	Total     int                 `json:"total"`
	Items     []AugmentDetailView `json:"items"`
	SourceURL string              `json:"source_url"`
}
