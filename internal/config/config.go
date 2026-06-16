// Package config centralises every knob the reviewer cares about. All values
// come from environment variables so the same binary runs identically inside
// a GitHub Action and on a developer laptop.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config is the parsed runtime configuration for one review run.
type Config struct {
	// GitHub
	GitHubAppID          int64
	GitHubAppPrivateKey  string
	GitHubInstallationID int64

	// Trigger filter — only review PRs where the requested reviewer matches.
	// Empty means "review every PR the App can see".
	ReviewerLogin string

	// LLM
	OpenAIAPIKey string
	Model        string // e.g. "gpt-5.1", "gpt-4.1", "gpt-5-mini"
	MaxTokens    int
	Temperature  float64

	// Review policy
	MaxInlineComments   int
	MaxFilesToReview    int
	MaxDiffBytesPerFile int
	SkipDraftPRs        bool
	AllowedPriorities   []string // P0, P1, P2, P3
	PostSummaryComment  bool
}

// FromEnv reads config from environment variables. Returns an error if a
// required value is missing. Required: GitHubAppID, GitHubAppPrivateKey,
// GitHubInstallationID, OpenAIAPIKey.
func FromEnv() (*Config, error) {
	c := &Config{
		ReviewerLogin:       os.Getenv("REVIEWER_LOGIN"),
		OpenAIAPIKey:        os.Getenv("OPENAI_API_KEY"),
		Model:               getenv("REVIEWER_MODEL", "gpt-5.1"),
		MaxTokens:           getenvInt("REVIEWER_MAX_TOKENS", 4096),
		Temperature:         getenvFloat("REVIEWER_TEMPERATURE", 0.2),
		MaxInlineComments:   getenvInt("REVIEWER_MAX_INLINE", 20),
		MaxFilesToReview:    getenvInt("REVIEWER_MAX_FILES", 50),
		MaxDiffBytesPerFile: getenvInt("REVIEWER_MAX_DIFF_BYTES", 50_000),
		SkipDraftPRs:        getenvBool("REVIEWER_SKIP_DRAFT", true),
		PostSummaryComment:  getenvBool("REVIEWER_POST_SUMMARY", true),
		AllowedPriorities:   strings.Split(getenv("REVIEWER_PRIORITIES", "P0,P1,P2,P3"), ","),
	}

	var err error
	if c.GitHubAppID, err = getenvInt64("GITHUB_APP_ID"); err != nil {
		return nil, fmt.Errorf("GITHUB_APP_ID: %w", err)
	}
	c.GitHubAppPrivateKey = os.Getenv("GITHUB_APP_PRIVATE_KEY")
	if c.GitHubAppPrivateKey == "" {
		return nil, fmt.Errorf("GITHUB_APP_PRIVATE_KEY is required")
	}
	if c.GitHubInstallationID, err = getenvInt64("GITHUB_INSTALLATION_ID"); err != nil {
		return nil, fmt.Errorf("GITHUB_INSTALLATION_ID: %w", err)
	}
	if c.OpenAIAPIKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required")
	}

	return c, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getenvInt64(key string) (int64, error) {
	v := os.Getenv(key)
	if v == "" {
		return 0, fmt.Errorf("required env var not set")
	}
	return strconv.ParseInt(v, 10, 64)
}

func getenvFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func getenvBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}
