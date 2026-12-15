package main

import (
	"context"
	"fmt"
	"log"

	"assistant_ai/internal/config"
	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	if err := cfg.ValidateLLM(); err != nil {
		log.Fatalf("invalid llm config: %v", err)
	}

	client := openai.NewClient(
		option.WithAPIKey(cfg.AI.LLM.APIKey),
		option.WithBaseURL(cfg.AI.LLM.BaseURL),
	)

	ctx, cancel := context.WithTimeout(context.Background(), cfg.AI.LLM.Timeout)
	defer cancel()

	chatCompletion, err := client.Chat.Completions.New(
		ctx, openai.ChatCompletionNewParams{
			Messages: []openai.ChatCompletionMessageParamUnion{
				openai.UserMessage("你是谁"),
			},
			Model: cfg.AI.LLM.Model,
		},
	)
	if err != nil {
		log.Fatalf("chat completion failed: %v", err)
	}

	fmt.Println(chatCompletion.Choices[0].Message.Content)
}
