package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	einoMCP "github.com/cloudwego/eino-ext/components/tool/mcp"
	einoTool "github.com/cloudwego/eino/components/tool"
	mcpClient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"go.uber.org/zap"
)

const defaultReconnectCooldown = 5 * time.Second

// MCPCaller 抽象 Eino MCP 工具集与按名称直调能力，便于 DynamicSyncer、ToolRunner 与离线单元测试解耦。
type MCPCaller interface {
	Tools() []einoTool.BaseTool
	Invoke(ctx context.Context, toolName string, args map[string]any) (string, error)
	Close() error
}

// AramMayhemMCPClient 通过 Streamable HTTP 连接独立运行的 arammayhem MCP Server，
// 支持懒连接、断线自动重连、健康探测（Ping），并通过 Eino 官方扩展转换为 []tool.BaseTool。
type AramMayhemMCPClient struct {
	endpoint          string
	timeout           time.Duration
	reconnectCooldown time.Duration
	log               *zap.Logger

	mu          sync.RWMutex
	cli         *mcpClient.Client
	tools       []einoTool.BaseTool
	invokable   map[string]einoTool.InvokableTool
	connected   bool
	lastAttempt time.Time
}

// NewAramMayhemMCPClient 立即建立 Streamable HTTP MCP 连接，握手失败时直接返回错误。
func NewAramMayhemMCPClient(
	ctx context.Context,
	endpoint string,
	timeout time.Duration,
	log *zap.Logger,
) (*AramMayhemMCPClient, error) {
	c, err := newBaseClient(endpoint, timeout, log)
	if err != nil {
		return nil, err
	}
	if err := c.connect(ctx, true); err != nil {
		return nil, err
	}
	return c, nil
}

// NewLazyAramMayhemMCPClient 创建支持懒连接与断线自动重连的 MCP 客户端：
// 启动时会尝试连接一次（若 MCP Server 尚未就绪仅记录 Warn 而不阻断主服务启动），后续调用会自动按退避间隔重连。
func NewLazyAramMayhemMCPClient(
	ctx context.Context,
	endpoint string,
	timeout time.Duration,
	log *zap.Logger,
) (*AramMayhemMCPClient, error) {
	c, err := newBaseClient(endpoint, timeout, log)
	if err != nil {
		return nil, err
	}
	initTimeout := timeout
	if initTimeout > 5*time.Second {
		initTimeout = 5 * time.Second
	}
	initCtx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	if connErr := c.connect(initCtx, true); connErr != nil {
		c.log.Warn("initial arammayhem mcp connect failed; will lazily reconnect on demand",
			zap.String("endpoint", c.endpoint),
			zap.Error(connErr),
		)
	}
	return c, nil
}

func newBaseClient(endpoint string, timeout time.Duration, log *zap.Logger) (*AramMayhemMCPClient, error) {
	if log == nil {
		log = zap.L()
	}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("mcp endpoint cannot be empty")
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &AramMayhemMCPClient{
		endpoint:          endpoint,
		timeout:           timeout,
		reconnectCooldown: defaultReconnectCooldown,
		log:               log,
		invokable:         make(map[string]einoTool.InvokableTool),
	}, nil
}

func (c *AramMayhemMCPClient) connect(ctx context.Context, force bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.connected && c.cli != nil {
		return nil
	}
	if !force && !c.lastAttempt.IsZero() && time.Since(c.lastAttempt) < c.reconnectCooldown {
		return fmt.Errorf("mcp server (%s) temporarily unavailable; reconnect cooling down", c.endpoint)
	}
	c.lastAttempt = time.Now()

	// 清理旧连接
	if c.cli != nil {
		_ = c.cli.Close()
		c.cli = nil
	}

	cli, err := mcpClient.NewStreamableHttpClient(c.endpoint, transport.WithHTTPTimeout(c.timeout))
	if err != nil {
		return fmt.Errorf("create streamable http mcp client (%s): %w", c.endpoint, err)
	}

	initCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	if err := cli.Start(initCtx); err != nil {
		_ = cli.Close()
		return fmt.Errorf("start mcp client (%s): %w", c.endpoint, err)
	}

	initReq := mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo: mcp.Implementation{
				Name:    "assistant_ai",
				Version: "1.0.0",
			},
		},
	}
	if _, err := cli.Initialize(initCtx, initReq); err != nil {
		_ = cli.Close()
		return fmt.Errorf("initialize mcp session (%s): %w", c.endpoint, err)
	}

	tools, err := einoMCP.GetTools(initCtx, &einoMCP.Config{Cli: cli})
	if err != nil {
		_ = cli.Close()
		return fmt.Errorf("load eino mcp tools (%s): %w", c.endpoint, err)
	}

	invokable := make(map[string]einoTool.InvokableTool, len(tools))
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		info, infoErr := t.Info(initCtx)
		if infoErr != nil || info == nil {
			continue
		}
		names = append(names, info.Name)
		if inv, ok := t.(einoTool.InvokableTool); ok {
			invokable[info.Name] = inv
		}
	}

	c.cli = cli
	c.tools = tools
	c.invokable = invokable
	c.connected = true

	c.log.Info("eino mcp client connected",
		zap.String("endpoint", c.endpoint),
		zap.Int("tool_count", len(tools)),
		zap.Strings("tools", names),
	)
	return nil
}

func (c *AramMayhemMCPClient) markDisconnected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connected = false
	if c.cli != nil {
		_ = c.cli.Close()
		c.cli = nil
	}
}

// Tools 返回已注册的所有 Eino BaseTool；若尚未连接则尝试一次短超时懒连接。
func (c *AramMayhemMCPClient) Tools() []einoTool.BaseTool {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	connected := c.connected
	tools := c.tools
	c.mu.RUnlock()

	if !connected {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := c.connect(ctx, false); err != nil {
			return nil
		}
		c.mu.RLock()
		tools = c.tools
		c.mu.RUnlock()
	}

	out := make([]einoTool.BaseTool, len(tools))
	copy(out, tools)
	return out
}

// Invoke 按工具名直接调用 MCP 工具，并在连接断开时自动重连重试一次，最终返回解包后的纯文本/JSON 负载。
func (c *AramMayhemMCPClient) Invoke(ctx context.Context, toolName string, args map[string]any) (string, error) {
	if c == nil {
		return "", fmt.Errorf("mcp client is nil")
	}
	if err := c.connect(ctx, false); err != nil {
		return "", err
	}

	if args == nil {
		args = map[string]any{}
	}
	argsBytes, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("marshal args for tool %q: %w", toolName, err)
	}

	raw, err := c.invokeOnce(ctx, toolName, string(argsBytes))
	if err != nil {
		// 发生传输/连接异常时断开并立即强制重连重试一次
		c.markDisconnected()
		if reconnErr := c.connect(ctx, true); reconnErr == nil {
			raw, err = c.invokeOnce(ctx, toolName, string(argsBytes))
		}
	}
	if err != nil {
		return "", err
	}
	return ExtractTextPayload(raw), nil
}

func (c *AramMayhemMCPClient) invokeOnce(ctx context.Context, toolName, argsJSON string) (string, error) {
	c.mu.RLock()
	inv, ok := c.invokable[toolName]
	c.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("mcp tool %q not found", toolName)
	}
	return inv.InvokableRun(ctx, argsJSON)
}

// Ping 对 MCP Server 执行真实健康探测（ListTools）；若连接已断则尝试重连。
func (c *AramMayhemMCPClient) Ping(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("mcp client is nil")
	}
	if err := c.connect(ctx, false); err != nil {
		return err
	}
	c.mu.RLock()
	cli := c.cli
	c.mu.RUnlock()
	if cli == nil {
		return fmt.Errorf("mcp client not connected")
	}

	if _, err := cli.ListTools(ctx, mcp.ListToolsRequest{}); err != nil {
		c.markDisconnected()
		return fmt.Errorf("mcp health probe failed: %w", err)
	}
	return nil
}

// Close 关闭底层 MCP 客户端连接。
func (c *AramMayhemMCPClient) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connected = false
	if c.cli == nil {
		return nil
	}
	err := c.cli.Close()
	c.cli = nil
	return err
}

// ExtractTextPayload 从 Eino MCP 工具返回的 CallToolResult JSON（{"content":[{"type":"text","text":"..."}]}）中提取纯文本。
// 若输入本身已是普通文本/业务 JSON，则原样返回。
func ExtractTextPayload(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return trimmed
	}

	var envelope struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil || len(envelope.Content) == 0 {
		return trimmed
	}

	var texts []string
	for _, item := range envelope.Content {
		if item.Text != "" {
			texts = append(texts, item.Text)
		}
	}
	if len(texts) == 0 {
		return trimmed
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}
