package guard

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unicode"
)

type trieNode struct {
	children map[rune]*trieNode
	word     string
}

// BlockedMatcher 基于 DFA 前缀树实现毫秒级违禁词与 Prompt 注入检测。
type BlockedMatcher struct {
	root *trieNode
}

// NewBlockedMatcher 从词条切片构建 DFA 匹配器。
func NewBlockedMatcher(words []string) *BlockedMatcher {
	m := &BlockedMatcher{
		root: &trieNode{children: make(map[rune]*trieNode)},
	}
	for _, w := range words {
		m.insert(w)
	}
	return m
}

// LoadBlockedMatcher 从文本文件加载违禁词库（每行一个词条，支持 # 注释）。
func LoadBlockedMatcher(path string) (*BlockedMatcher, error) {
	resolved, err := resolveFilePath(path, "configs/blocked_words.txt")
	if err != nil {
		return nil, err
	}
	f, err := os.Open(resolved)
	if err != nil {
		return nil, fmt.Errorf("open blocked words file %q: %w", resolved, err)
	}
	defer f.Close()

	var words []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		words = append(words, line)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan blocked words file %q: %w", resolved, err)
	}
	return NewBlockedMatcher(words), nil
}

func (m *BlockedMatcher) insert(raw string) {
	norm := normalizeForDFA(raw)
	if len(norm) == 0 {
		return
	}
	cur := m.root
	for _, r := range norm {
		if cur.children == nil {
			cur.children = make(map[rune]*trieNode)
		}
		next, ok := cur.children[r]
		if !ok {
			next = &trieNode{}
			cur.children[r] = next
		}
		cur = next
	}
	cur.word = strings.TrimSpace(raw)
}

// Match 检测文本是否命中违禁词，命中时返回命中的原始词条。
func (m *BlockedMatcher) Match(text string) (string, bool) {
	if m == nil || m.root == nil {
		return "", false
	}
	runes := normalizeForDFA(text)
	for i := 0; i < len(runes); i++ {
		cur := m.root
		for j := i; j < len(runes); j++ {
			next, ok := cur.children[runes[j]]
			if !ok {
				break
			}
			cur = next
			if cur.word != "" {
				return cur.word, true
			}
		}
	}
	return "", false
}

// normalizeForDFA 统一转小写并跳过空格与标点分隔符，防止通过插空格/符号绕过违禁词检测。
func normalizeForDFA(s string) []rune {
	out := make([]rune, 0, len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		out = append(out, r)
	}
	return out
}
