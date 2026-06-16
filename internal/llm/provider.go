// Package llm defines the provider interface and ships an OpenAI implementation.
// Other providers (Anthropic, GitHub Models) can be added by implementing
// Provider and registering them in New.
package llm

import (
	"context"
	"fmt"
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

// InlineComment is the unit of structured output the model must produce.
// It is exactly what we post to GitHub's inline review API.
type InlineComment struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Side     string `json:"side"`     // "RIGHT" (only value accepted by GitHub for new lines)
	Priority string `json:"priority"` // P0, P1, P2, P3
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// Response is the structured output we ask the model to return.
type Response struct {
	Summary  string          `json:"summary"`
	Comments []InlineComment `json:"comments"`
}

// Provider is the abstract interface every model backend must satisfy.
type Provider interface {
	// Review sends a code-review prompt and returns structured output.
	Review(ctx context.Context, req ReviewRequest) (*Response, error)
	Name() string
}

// ReviewRequest carries everything the model needs.
type ReviewRequest struct {
	SystemPrompt string
	UserPrompt   string
	Model        string
	MaxTokens    int
	Temperature  float64
}

// New returns a Provider for the given backend name. Currently only "openai"
// is supported; add more by extending this switch.
func New(backend, apiKey string) (Provider, error) {
	switch strings.ToLower(backend) {
	case "openai", "":
		return &OpenAIProvider{
			client: openai.NewClient(apiKey),
		}, nil
	default:
		return nil, fmt.Errorf("unsupported LLM backend %q (supported: openai)", backend)
	}
}
