package guard

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// Dictionary 承载 configs/lol_dictionary.yaml，供 InputGuard 快通与 QueryOptimizer L1 归一化共用。
type Dictionary struct {
	Champions      map[string]string `yaml:"champions"`
	Tiers          map[string]string `yaml:"tiers"`
	Bands          map[string]string `yaml:"bands"`
	Items          map[string]string `yaml:"items"`
	DomainKeywords []string          `yaml:"domain_keywords"`

	mu             sync.RWMutex
	championsLower map[string]string
	tiersLower     map[string]string
	bandsLower     map[string]string
	itemsLower     map[string]string
	fastPassTerms  []string
}

// LoadDictionary 加载 LOL 领域词典文件。
func LoadDictionary(path string) (*Dictionary, error) {
	resolved, err := resolveFilePath(path, "configs/lol_dictionary.yaml")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read lol dictionary %q: %w", resolved, err)
	}

	var dict Dictionary
	if err := yaml.Unmarshal(data, &dict); err != nil {
		return nil, fmt.Errorf("parse lol dictionary %q: %w", resolved, err)
	}
	dict.buildIndexes()
	return &dict, nil
}

func (d *Dictionary) buildIndexes() {
	d.championsLower = lowerMap(d.Champions)
	d.tiersLower = lowerMap(d.Tiers)
	d.bandsLower = lowerMap(d.Bands)
	d.itemsLower = lowerMap(d.Items)

	seen := make(map[string]struct{})
	addTerm := func(s string) {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" {
			return
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			d.fastPassTerms = append(d.fastPassTerms, k)
		}
	}

	for _, kw := range d.DomainKeywords {
		addTerm(kw)
	}
	for k, v := range d.championsLower {
		addTerm(k)
		addTerm(v)
	}
	for k, v := range d.bandsLower {
		addTerm(k)
		addTerm(v)
	}
	for k, v := range d.itemsLower {
		addTerm(k)
		addTerm(v)
	}
	// 长词优先匹配，便于日志展示更精准的命中词
	sort.Slice(d.fastPassTerms, func(i, j int) bool {
		return len([]rune(d.fastPassTerms[i])) > len([]rune(d.fastPassTerms[j]))
	})
}

// MergeChampions 动态合并全量英雄名/称号/英文名到词典与 L1 快通白名单（例如启动时合并 arammayhem 全量 173 位英雄），
// 防止未写入静态 yaml 的英雄（如赵信、千珏、梅尔等）触发 L2 LLM 拦截器误判或增加额外延迟。
func (d *Dictionary) MergeChampions(entries map[string]string) {
	if d == nil || len(entries) == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.championsLower == nil {
		d.championsLower = make(map[string]string)
	}
	seen := make(map[string]struct{}, len(d.fastPassTerms)+len(entries)*2)
	for _, t := range d.fastPassTerms {
		seen[t] = struct{}{}
	}
	addTerm := func(s string) {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" {
			return
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			d.fastPassTerms = append(d.fastPassTerms, k)
		}
	}

	changed := false
	for alias, std := range entries {
		lk := strings.ToLower(strings.TrimSpace(alias))
		std = strings.TrimSpace(std)
		if lk == "" || std == "" {
			continue
		}
		if _, exists := d.championsLower[lk]; !exists {
			d.championsLower[lk] = std
			changed = true
		}
		addTerm(lk)
		addTerm(std)
	}
	if changed {
		sort.Slice(d.fastPassTerms, func(i, j int) bool {
			return len([]rune(d.fastPassTerms[i])) > len([]rune(d.fastPassTerms[j]))
		})
	}
}

// SetBands 热更新当前大版本的专属机制/乐队映射与白名单（支持 4.0 -> 5.0 在线切换无需重启）。
func (d *Dictionary) SetBands(aliases map[string]string, optionNames []string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	next := make(map[string]string, len(aliases)+len(optionNames))
	for _, name := range optionNames {
		n := strings.TrimSpace(name)
		if n != "" {
			next[strings.ToLower(n)] = n
		}
	}
	for k, v := range aliases {
		lk := strings.ToLower(strings.TrimSpace(k))
		sv := strings.TrimSpace(v)
		if lk != "" && sv != "" {
			next[lk] = sv
		}
	}
	d.bandsLower = next

	seen := make(map[string]struct{}, len(d.fastPassTerms)+len(next)*2)
	for _, t := range d.fastPassTerms {
		seen[t] = struct{}{}
	}
	addTerm := func(s string) {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" {
			return
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			d.fastPassTerms = append(d.fastPassTerms, k)
		}
	}
	for k, v := range next {
		addTerm(k)
		addTerm(v)
	}
	sort.Slice(d.fastPassTerms, func(i, j int) bool {
		return len([]rune(d.fastPassTerms[i])) > len([]rune(d.fastPassTerms[j]))
	})
}

// ContainsLOLKeyword 判断文本是否明确包含 LOL 领域实体或术语（用于 L1 白名单快通）。
func (d *Dictionary) ContainsLOLKeyword(text string) (string, bool) {
	if d == nil {
		return "", false
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return "", false
	}
	d.mu.RLock()
	terms := d.fastPassTerms
	d.mu.RUnlock()
	for _, term := range terms {
		// 对纯 ASCII 短词（如 "ad", "ap", "cd", "ez", "vn"）做词边界检查，避免误把 "bad"/"apple"/"code" 当作 LOL 词
		if isPureASCII(term) && len(term) <= 4 {
			if containsASCIIWord(lower, term) {
				return term, true
			}
			continue
		}
		if strings.Contains(lower, term) {
			return term, true
		}
	}
	return "", false
}

// NormalizeChampion 将英雄外号/简称/常见错别字映射为标准中文名。
func (d *Dictionary) NormalizeChampion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if d == nil || trimmed == "" {
		return trimmed
	}
	d.mu.RLock()
	std, ok := d.championsLower[strings.ToLower(trimmed)]
	d.mu.RUnlock()
	if ok {
		return std
	}
	return trimmed
}

// NormalizeTier 将海克斯位阶简称映射为标准位阶（棱彩/黄金/白银）。
func (d *Dictionary) NormalizeTier(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if d == nil || trimmed == "" {
		return trimmed
	}
	if std, ok := d.tiersLower[strings.ToLower(trimmed)]; ok {
		return std
	}
	return trimmed
}

// NormalizeBand 将 4.0 乐队简称映射为标准乐队名。
func (d *Dictionary) NormalizeBand(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if d == nil || trimmed == "" {
		return trimmed
	}
	if std, ok := d.bandsLower[strings.ToLower(trimmed)]; ok {
		return std
	}
	return trimmed
}

// NormalizeItem 将装备简称映射为标准装备名。
func (d *Dictionary) NormalizeItem(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if d == nil || trimmed == "" {
		return trimmed
	}
	if std, ok := d.itemsLower[strings.ToLower(trimmed)]; ok {
		return std
	}
	return trimmed
}

// ExtractChampionFromText 尝试从自然语言句子中提取英雄标准名（长别名优先）。
func (d *Dictionary) ExtractChampionFromText(text string) string {
	if d == nil {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return ""
	}
	d.mu.RLock()
	keys := make([]string, 0, len(d.championsLower))
	for k := range d.championsLower {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return len([]rune(keys[i])) > len([]rune(keys[j]))
	})
	for _, k := range keys {
		if isPureASCII(k) && len(k) <= 4 {
			if containsASCIIWord(lower, k) {
				val := d.championsLower[k]
				d.mu.RUnlock()
				return val
			}
			continue
		}
		if strings.Contains(lower, k) {
			val := d.championsLower[k]
			d.mu.RUnlock()
			return val
		}
	}
	d.mu.RUnlock()
	return ""
}

// ExtractBandFromText 尝试从自然语言句子中提取 4.0 乐队标准名。
func (d *Dictionary) ExtractBandFromText(text string) string {
	if d == nil {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return ""
	}
	for k, v := range d.bandsLower {
		if isPureASCII(k) && len(k) <= 4 {
			if containsASCIIWord(lower, k) {
				return v
			}
			continue
		}
		if strings.Contains(lower, k) {
			return v
		}
	}
	return ""
}

func lowerMap(src map[string]string) map[string]string {
	out := make(map[string]string, len(src))
	for k, v := range src {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk != "" {
			out[lk] = strings.TrimSpace(v)
		}
	}
	return out
}

func isPureASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func containsASCIIWord(text, word string) bool {
	start := 0
	for {
		idx := strings.Index(text[start:], word)
		if idx == -1 {
			return false
		}
		pos := start + idx
		end := pos + len(word)

		leftOK := pos == 0 || !isASCIILetterOrDigit(text[pos-1])
		rightOK := end == len(text) || !isASCIILetterOrDigit(text[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func isASCIILetterOrDigit(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func resolveFilePath(path, fallback string) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = fallback
	}
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if !filepath.IsAbs(path) {
		if root := findProjectRoot(); root != "" {
			candidate := filepath.Join(root, path)
			if _, err := os.Stat(candidate); err == nil {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("file %q not found", path)
}

func findProjectRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
