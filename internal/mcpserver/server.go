package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"assistant_ai/internal/mcpserver/arammayhem"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/zap"
)

const (
	ServerName    = "arammayhem-mcp"
	ServerVersion = "1.0.0"

	ToolGetLatestPatch       = "get_latest_patch"
	ToolGetChampionTierList  = "get_champion_tier_list"
	ToolGetChampionBuild     = "get_champion_build"
	ToolSearchAugmentCombos  = "search_augment_combos"
	ToolSearchAugments       = "search_augments"
)

// NewAramMayhemMCPServer 构建注册了 5 个海克斯大乱斗实时数据工具的 MCP Server。
func NewAramMayhemMCPServer(client *arammayhem.Client, log *zap.Logger) *server.MCPServer {
	if log == nil {
		log = zap.L()
	}

	s := server.NewMCPServer(
		ServerName,
		ServerVersion,
		server.WithToolCapabilities(false),
		server.WithRecovery(),
	)

	// 1. get_latest_patch
	s.AddTool(
		mcp.NewTool(
			ToolGetLatestPatch,
			mcp.WithDescription("获取 arammayhem.com 当前最新的《英雄联盟》海克斯大乱斗版本号（如 26.24）及英雄/海克斯总数。"),
		),
		func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			res, err := client.GetLatestPatch(ctx)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return toJSONToolResult(res)
		},
	)

	// 2. get_champion_tier_list
	s.AddTool(
		mcp.NewTool(
			ToolGetChampionTierList,
			mcp.WithDescription("查询海克斯大乱斗当前版本的英雄强度梯队榜（包含胜率、梯队 S+/S/A/B/C 与排名）。"),
			mcp.WithString("tier", mcp.Description("可选：按强度梯队筛选，例如 S+、S、A、B")),
			mcp.WithNumber("limit", mcp.Description("返回条数上限，默认 20，最大 100")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			tier := req.GetString("tier", "")
			limit := req.GetInt("limit", 20)
			res, err := client.GetChampionTierList(ctx, tier, limit)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return toJSONToolResult(res)
		},
	)

	// 3. get_champion_build
	s.AddTool(
		mcp.NewTool(
			ToolGetChampionBuild,
			mcp.WithDescription("查询指定英雄在海克斯大乱斗当前版本的真实胜率、登场率、棱彩/黄金/白银优先海克斯推荐、推荐出装与精选联动组合。支持中文名、国服外号（如卡莎/螃蟹/大树/vn/诺手）或英文名。"),
			mcp.WithString("champion", mcp.Required(), mcp.Description("英雄名称、外号或英文 ID，例如：卡莎、厄加特、螃蟹、亚索、Kaisa")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			champ, err := req.RequireString("champion")
			if err != nil {
				return mcp.NewToolResultError("missing required parameter 'champion'"), nil
			}
			log.Info("mcp tool call: get_champion_build", zap.String("champion", champ))
			res, err := client.GetChampionBuild(ctx, champ)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return toJSONToolResult(res)
		},
	)

	// 4. search_augment_combos
	s.AddTool(
		mcp.NewTool(
			ToolSearchAugmentCombos,
			mcp.WithDescription("按英雄、海克斯名称或组合类型（神级/强力/娱乐/黑科技/陷阱）检索海克斯大乱斗的联动组合与玩法说明。"),
			mcp.WithString("champion", mcp.Description("可选：按英雄名称或外号筛选")),
			mcp.WithString("augment", mcp.Description("可选：按海克斯名称筛选，例如：秘术冲拳、虚幻武器、装甲冲击")),
			mcp.WithString("type", mcp.Description("可选：按组合类型筛选，如 神级、强力、娱乐、黑科技、陷阱")),
			mcp.WithNumber("limit", mcp.Description("返回条数上限，默认 10，最大 30")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			champ := req.GetString("champion", "")
			aug := req.GetString("augment", "")
			comboType := req.GetString("type", "")
			limit := req.GetInt("limit", 10)
			res, err := client.SearchAugmentCombos(ctx, champ, aug, comboType, limit)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return toJSONToolResult(res)
		},
	)

	// 5. search_augments
	s.AddTool(
		mcp.NewTool(
			ToolSearchAugments,
			mcp.WithDescription("查询指定海克斯强化符文（可一次传多个名称用于局内三选一）或按位阶筛选（棱彩/黄金/白银）的完整中文机制说明。"),
			mcp.WithArray("names", mcp.WithStringItems(), mcp.Description("可选：要查询的海克斯名称列表，如 [\"秘术冲拳\",\"虚幻武器\",\"尤里卡\"]")),
			mcp.WithString("rarity", mcp.Description("可选：按位阶筛选：棱彩 / 黄金 / 白银")),
			mcp.WithNumber("limit", mcp.Description("返回条数上限，默认 15，最大 50")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			names := req.GetStringSlice("names", nil)
			rarity := req.GetString("rarity", "")
			limit := req.GetInt("limit", 15)
			res, err := client.SearchAugments(ctx, names, rarity, limit)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return toJSONToolResult(res)
		},
	)

	return s
}

func toJSONToolResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal tool result failed: %v", err)), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}
