package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"assistant_ai/internal/config"
	"github.com/cloudwego/eino/components/embedding"
)

const defaultEmbedConcurrency = 4

// ArkEmbedder 实现 Eino embedding.Embedder 接口，对接火山方舟 doubao-embedding-vision 多模态向量接口。
type ArkEmbedder struct {
	baseURL     string
	apiKey      string
	model       string
	dimensions  int
	httpClient  *http.Client
	concurrency int
}

// NewArkEmbedder 根据 EmbeddingConfig 创建火山方舟多模态 Embedder。
func NewArkEmbedder(cfg config.EmbeddingConfig) (*ArkEmbedder, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("embedding api_key is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("embedding model is required")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://ark.cn-beijing.volces.com/api/v3"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &ArkEmbedder{
		baseURL:     baseURL,
		apiKey:      cfg.APIKey,
		model:       cfg.Model,
		dimensions:  cfg.Dimensions,
		httpClient:  &http.Client{Timeout: timeout},
		concurrency: defaultEmbedConcurrency,
	}, nil
}

// GetType 实现 Eino components.Typer 接口。
func (e *ArkEmbedder) GetType() string { return "ArkMultimodalEmbedder" }

// EmbedStrings 实现 Eino embedding.Embedder 接口，支持并发批量将多段文本向量化。
func (e *ArkEmbedder) EmbedStrings(ctx context.Context, texts []string, _ ...embedding.Option) ([][]float64, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	results := make([][]float64, len(texts))
	errs := make([]error, len(texts))

	sem := make(chan struct{}, e.concurrency)
	var wg sync.WaitGroup

	for i, text := range texts {
		wg.Add(1)
		go func(idx int, t string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[idx] = ctx.Err()
				return
			}
			vec, err := e.EmbedMultimodal(ctx, t, "")
			if err != nil {
				errs[idx] = fmt.Errorf("embed chunk[%d]: %w", idx, err)
				return
			}
			results[idx] = vec
		}(i, text)
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

// EmbedMultimodal 支持纯文本或图文混合向量化（imageDataURL 可选，为公网 URL 或 data:image/...;base64,...）。
func (e *ArkEmbedder) EmbedMultimodal(ctx context.Context, text, imageDataURL string) ([]float64, error) {
	var inputs []map[string]any
	if t := strings.TrimSpace(text); t != "" {
		inputs = append(inputs, map[string]any{
			"type": "text",
			"text": t,
		})
	}
	if img := strings.TrimSpace(imageDataURL); img != "" {
		inputs = append(inputs, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": img},
		})
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("empty embedding input")
	}

	payload := map[string]any{
		"model": e.model,
		"input": inputs,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	endpoint := e.baseURL + "/embeddings/multimodal"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+e.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call ark multimodal embedding failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read ark embedding response failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ark embedding status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	vec, err := parseArkEmbeddingResponse(raw)
	if err != nil {
		return nil, err
	}
	if e.dimensions > 0 && len(vec) > e.dimensions {
		vec = vec[:e.dimensions]
	}
	return vec, nil
}

func parseArkEmbeddingResponse(raw []byte) ([]float64, error) {
	// 火山方舟 /embeddings/multimodal 返回 {"data": {"embedding": [...]}}，同时兼容 OpenAI 数组格式 {"data": [{"embedding": [...]}]}
	var objResp struct {
		Data struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &objResp); err == nil && len(objResp.Data.Embedding) > 0 {
		return objResp.Data.Embedding, nil
	}

	var arrResp struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &arrResp); err == nil && len(arrResp.Data) > 0 && len(arrResp.Data[0].Embedding) > 0 {
		return arrResp.Data[0].Embedding, nil
	}

	return nil, fmt.Errorf("unexpected ark embedding response format: %s", string(raw))
}

var _ embedding.Embedder = (*ArkEmbedder)(nil)
