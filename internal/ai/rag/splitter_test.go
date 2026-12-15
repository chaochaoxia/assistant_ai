package rag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitMarkdownOn40KnowledgeBase(t *testing.T) {
	mdPath := filepath.Join("..", "..", "..", "knowledge", "lol_aram_hextech_4_0.md")
	data, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read knowledge md failed: %v", err)
	}

	chunks := SplitMarkdown(string(data), 800)
	if len(chunks) < 25 {
		t.Fatalf("expected >= 25 semantic chunks from 4.0 static knowledge md, got %d", len(chunks))
	}

	var foundMystic, foundRemoved, foundAlias bool
	for _, c := range chunks {
		if strings.Contains(c.Heading, "秘术冲拳") {
			foundMystic = true
		}
		if strings.Contains(c.Heading, "已移除") && strings.Contains(c.Content, "暴击飞弹") {
			foundRemoved = true
		}
		if strings.Contains(c.Heading, "外号") && strings.Contains(c.Content, "卡莎") {
			foundAlias = true
		}
		if strings.Contains(c.Heading, "英雄攻略：") {
			t.Errorf("static knowledge doc should not contain hardcoded hero guide section: %s", c.Heading)
		}
	}
	if !foundMystic {
		t.Error("expected a static augment chunk for 秘术冲拳")
	}
	if !foundRemoved {
		t.Error("expected a chunk for 4.0 removed augments containing 暴击飞弹")
	}
	if !foundAlias {
		t.Error("expected a static hero alias chunk containing 卡莎")
	}
}

func TestParseArkEmbeddingResponseBothFormats(t *testing.T) {
	objJSON := `{"data":{"embedding":[0.1,0.2,0.3]}}`
	v1, err := parseArkEmbeddingResponse([]byte(objJSON))
	if err != nil || len(v1) != 3 {
		t.Fatalf("object format parse failed: v=%v err=%v", v1, err)
	}

	arrJSON := `{"data":[{"embedding":[0.4,0.5]}]}`
	v2, err := parseArkEmbeddingResponse([]byte(arrJSON))
	if err != nil || len(v2) != 2 {
		t.Fatalf("array format parse failed: v=%v err=%v", v2, err)
	}
}
