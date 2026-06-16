package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

// OpenAIProvider calls any OpenAI-compatible Chat Completions endpoint with
// JSON-mode forced output and a small wrapper that strips code fences.
type OpenAIProvider struct {
	client *openai.Client
}

func (p *OpenAIProvider) Name() string { return "openai" }

// jsonFence matches ```json ... ``` or ``` ... ``` blocks.
var jsonFence = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")

func (p *OpenAIProvider) Review(ctx context.Context, req ReviewRequest) (*Response, error) {
	model := req.Model
	if model == "" {
		model = "gpt-5.1"
	}

	resp, err := p.client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model: model,
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: req.SystemPrompt},
			{Role: openai.ChatMessageRoleUser, Content: req.UserPrompt},
		},
		ResponseFormat: &openai.ChatCompletionResponseFormat{Type: "json_object"},
		Temperature:    float32(req.Temperature),
		MaxTokens:      req.MaxTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("openai chat completion: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("openai returned no choices")
	}

	raw := strings.TrimSpace(resp.Choices[0].Message.Content)
	if m := jsonFence.FindStringSubmatch(raw); len(m) == 2 {
		raw = m[1]
	}
	var out Response
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("decode model JSON: %w (raw: %.200s)", err, raw)
	}
	return &out, nil
}
