package rag

import (
	"strings"
)

// SplitChunk 表示切分后的单个知识语义块。
type SplitChunk struct {
	Index   int
	Section string
	Heading string
	Content string
}

// SplitMarkdown 按 Markdown 二级/三级标题（## / ###）将文档切分为自包含语义块；
// 超出 maxChars 时按空行段落继续拆分，并保留标题前缀以保证每块语义完整。
func SplitMarkdown(doc string, maxChars int) []SplitChunk {
	if maxChars <= 0 {
		maxChars = 800
	}

	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")

	var (
		currentH2   string
		currentH3   string
		buf         strings.Builder
		rawSections []SplitChunk
	)

	flush := func() {
		body := strings.TrimSpace(buf.String())
		buf.Reset()
		if body == "" {
			return
		}
		heading := currentH3
		if heading == "" {
			heading = currentH2
		}
		// 跳过只有文档顶层简介/分隔线且无实质章节内容的极短块
		if heading == "" && len([]rune(body)) < 20 {
			return
		}
		content := body
		if heading != "" && !strings.HasPrefix(body, "#") {
			content = "### " + heading + "\n" + body
		}
		rawSections = append(rawSections, SplitChunk{
			Section: currentH2,
			Heading: heading,
			Content: content,
		})
	}

	for _, rawLine := range lines {
		line := strings.TrimRight(rawLine, " \t")
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "## ") && !strings.HasPrefix(trimmed, "### ") {
			flush()
			currentH2 = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			currentH3 = ""
			continue
		}
		if strings.HasPrefix(trimmed, "### ") {
			flush()
			currentH3 = strings.TrimSpace(strings.TrimPrefix(trimmed, "### "))
			continue
		}
		if trimmed == "---" || strings.HasPrefix(trimmed, "# ") {
			continue
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	flush()

	// 对超长块按段落二次切分，保持每个块都在合理向量窗口内
	var out []SplitChunk
	for _, sec := range rawSections {
		if len([]rune(sec.Content)) <= maxChars {
			sec.Index = len(out)
			out = append(out, sec)
			continue
		}
		parts := splitByParagraphs(sec.Content, sec.Heading, maxChars)
		for _, p := range parts {
			out = append(out, SplitChunk{
				Index:   len(out),
				Section: sec.Section,
				Heading: sec.Heading,
				Content: p,
			})
		}
	}
	return out
}

func splitByParagraphs(content, heading string, maxChars int) []string {
	paras := strings.Split(content, "\n\n")
	prefix := ""
	if heading != "" {
		prefix = "### " + heading + "\n"
	}

	var (
		chunks []string
		cur    strings.Builder
	)
	flush := func() {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" {
			chunks = append(chunks, s)
		}
	}

	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if cur.Len() > 0 && len([]rune(cur.String()))+len([]rune(p))+2 > maxChars {
			flush()
		}
		if cur.Len() == 0 && prefix != "" && !strings.HasPrefix(p, "### ") {
			cur.WriteString(prefix)
		} else if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
	}
	flush()
	return chunks
}
