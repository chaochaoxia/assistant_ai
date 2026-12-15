package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/config"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/database"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/service"
)

func main() {
	filePath := flag.String("file", "knowledge/lol_aram_hextech_4_0.md", "path to markdown knowledge file")
	visibility := flag.String("visibility", model.VisibilityPublic, "document visibility: public | private")
	verifyQuery := flag.String("query", "", "optional search query to test immediately after ingestion")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}
	log, err := logger.Init(cfg.Log)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init logger failed: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	db, err := database.NewPostgres(cfg.Database, log, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect postgres failed: %v\n", err)
		os.Exit(1)
	}
	defer database.Close(db)

	embedder, err := rag.NewArkEmbedder(cfg.AI.Embedding)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init ark embedder failed: %v\n", err)
		os.Exit(1)
	}

	kRepo := repo.NewKnowledgeRepository(db)
	retriever := rag.NewRetriever(embedder, kRepo, cfg.AI.RAG.TopK, cfg.AI.RAG.MinScore, log)
	kSvc := service.NewKnowledgeService(kRepo, embedder, retriever, log, cfg.AI.RAG.MaxChunkChars)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	start := time.Now()
	doc, err := kSvc.IngestLocalFile(ctx, nil, *visibility, *filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ingest failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Ingested OK! id=%s title=%q visibility=%s chunks=%d status=%s elapsed=%v\n",
		doc.ID, doc.Title, doc.Visibility, doc.ChunkCount, doc.Status, time.Since(start).Round(time.Millisecond))

	if *verifyQuery != "" {
		hits, err := kSvc.Search(ctx, "", *verifyQuery, 3)
		if err != nil {
			fmt.Fprintf(os.Stderr, "verify search failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("\n=== Search Verify: %q (hits=%d) ===\n", *verifyQuery, len(hits))
		for i, h := range hits {
			fmt.Printf("#%d [score=%.4f] %s\n", i+1, h.Score, h.Heading)
		}
	}
}
