package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/config"
	"assistant_ai/internal/mcpserver"
	"assistant_ai/internal/mcpserver/arammayhem"
	"assistant_ai/internal/pkg/cache"
	"assistant_ai/internal/pkg/logger"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/zap"
)

func main() {
	transport := flag.String("transport", "http", "MCP transport mode: http | stdio")
	addrFlag := flag.String("addr", "", "HTTP listen address (defaults to config mcp.arammayhem.addr, e.g. 127.0.0.1:8081)")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}

	// stdio 模式下 stdout 专用于 JSON-RPC 通信，日志输出到 stderr/文件避免污染协议流
	logCfg := cfg.Log
	if strings.EqualFold(*transport, "stdio") && (logCfg.Output == "" || logCfg.Output == "stdout") {
		logCfg.Output = "file"
		if logCfg.Filename == "" {
			logCfg.Filename = "logs/mcp-arammayhem.log"
		}
	}
	log, err := logger.Init(logCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init logger failed: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	// 连接 Redis（不可用时自动降级直连站点，不阻断启动）
	redisCache, err := cache.NewRedis(cfg.Redis)
	if err != nil {
		log.Warn("redis unavailable; mcp server will run without redis cache", zap.Error(err))
	} else {
		defer func() { _ = redisCache.Close() }()
		log.Info("redis cache connected", zap.String("addr", cfg.Redis.Addr), zap.Int("db", cfg.Redis.DB))
	}

	dict, err := guard.LoadDictionary(cfg.AI.Pipeline.DictionaryFile)
	if err != nil {
		log.Warn("load lol dictionary failed; alias mapping disabled", zap.Error(err))
	}

	aramClient := arammayhem.NewClient(
		cfg.MCP.AramMayhem.BaseURL,
		redisCache,
		dict,
		cfg.MCP.AramMayhem.PatchTTL,
		cfg.MCP.AramMayhem.DataTTL,
		cfg.MCP.AramMayhem.Timeout,
		log,
	)

	mcpSrv := mcpserver.NewAramMayhemMCPServer(aramClient, log)

	if strings.EqualFold(*transport, "stdio") {
		log.Info("starting arammayhem MCP server in stdio mode")
		if err := server.ServeStdio(mcpSrv); err != nil {
			log.Fatal("mcp stdio server exited with error", zap.Error(err))
		}
		return
	}

	addr := strings.TrimSpace(*addrFlag)
	if addr == "" {
		addr = cfg.MCP.AramMayhem.Addr
	}
	if addr == "" {
		addr = "127.0.0.1:8081"
	}

	httpSrv := server.NewStreamableHTTPServer(
		mcpSrv,
		server.WithEndpointPath("/mcp"),
		server.WithStateLess(true),
	)

	errCh := make(chan error, 1)
	go func() {
		log.Info("arammayhem MCP Streamable HTTP server starting",
			zap.String("addr", addr),
			zap.String("endpoint", "http://"+addr+"/mcp"),
		)
		if serveErr := httpSrv.Start(addr); serveErr != nil {
			errCh <- serveErr
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case serveErr := <-errCh:
		log.Fatal("mcp http server failed", zap.Error(serveErr))
	case sig := <-quit:
		log.Info("shutdown signal received", zap.String("signal", sig.String()))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		log.Error("mcp http server shutdown failed", zap.Error(err))
	}
	log.Info("arammayhem MCP server stopped gracefully")
}
