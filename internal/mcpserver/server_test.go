package mcpserver

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"assistant_ai/internal/mcpserver/arammayhem"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"go.uber.org/zap"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMCPServerInProcessTools(t *testing.T) {
	mockClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body string
			ct := "application/json"
			switch r.URL.Path {
			case "/search-index/zh-cn.json":
				body = `{
					"patch":"26.24","locale":"zh-cn",
					"champions":[{"id":"Kaisa","championId":"Kaisa","name":{"en":"Kai'Sa","zh-CN":"虚空之女"},"title":{"zh-CN":"卡莎"},"tier":"A","winRate":"48.33%"}],
					"augments":[{"id":"mystic_punch","name":{"en":"Mystic Punch","zh-CN":"秘术冲拳"},"rarity":"prismatic","description":{"zh-CN":"普攻命中减少[stat:cd]1.25秒[/stat]技能冷却"}}],
					"combos":[{"championId":"Kaisa","augmentIds":["mystic_punch"],"desc":{"zh-CN":"卡莎秘术冲拳无限刷Q"},"tier":"S"}]
				}`
			case "/zh-cn/combo-index-data.json":
				body = `{
					"schemaVersion":2,"totalCombos":1,
					"typeLabels":{"god":"神级","entertainment":"娱乐"},
					"cards":[{"id":1,"championId":"Kaisa","augmentId":"mystic_punch","description":"卡莎秘术冲拳无限刷Q","tier":"S","types":["god"]}]
				}`
			case "/zh-cn/build/kaisa/":
				ct = "text/html"
				body = `
					<script type="application/ld+json">{"@type":"ItemList","itemListElement":[{"@type":"ListItem","position":1,"name":"海妖杀手","url":"https://arammayhem.com/zh-cn/items/kraken_slayer/"}]}</script>
					<h2>虚空之女 海克斯大乱斗出装</h2>
					<div>胜率 48.33% 登场率 13.61% 梯队 A #41 数据日期 2026-12-13</div>
					<h3>棱彩强化符文</h3>
					<div><img alt="秘术冲拳"><span>秘术冲拳</span><span>S · #1</span><span>登场率:</span><span>12.00%</span></div>
					<h3>金色强化符文</h3>
					<h3>银色强化符文</h3>
					<h2>海克斯大乱斗出装与强化</h2>
				`
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not found")),
					Header:     make(http.Header),
				}, nil
			}
			h := make(http.Header)
			h.Set("Content-Type", ct)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     h,
			}, nil
		}),
	}

	aramClient := arammayhem.NewClient("https://arammayhem.com", nil, nil, time.Minute, time.Minute, 5*time.Second, zap.NewNop())
	aramClient.SetHTTPClient(mockClient)
	mcpSrv := NewAramMayhemMCPServer(aramClient, zap.NewNop())

	c, err := client.NewInProcessClient(mcpSrv)
	if err != nil {
		t.Fatalf("NewInProcessClient failed: %v", err)
	}
	defer c.Close()

	ctx := context.Background()
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "test-client", Version: "1.0.0"}
	if _, err := c.Initialize(ctx, initReq); err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}

	toolsResp, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsResp.Tools) != 5 {
		t.Fatalf("expected 5 MCP tools, got %d", len(toolsResp.Tools))
	}

	callReq := mcp.CallToolRequest{}
	callReq.Params.Name = ToolGetChampionBuild
	callReq.Params.Arguments = map[string]any{"champion": "卡莎"}
	res, err := c.CallTool(ctx, callReq)
	if err != nil {
		t.Fatalf("CallTool get_champion_build failed: %v", err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected tool error result: %+v", res)
	}
	textContent, ok := res.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("expected TextContent, got %T", res.Content[0])
	}
	for _, want := range []string{`"patch":"26.24"`, `"海妖杀手"`, `"秘术冲拳"`, `"48.33%"`} {
		if !strings.Contains(textContent.Text, want) {
			t.Errorf("tool output missing %q, got:\n%s", want, textContent.Text)
		}
	}
}
