package config

import (
	"os"
	"testing"
)

func TestFromEnv_MissingRequired(t *testing.T) {
	// Make sure nothing leaks from the test runner's env into our test.
	clear := []string{
		"GITHUB_APP_ID", "GITHUB_APP_PRIVATE_KEY", "GITHUB_INSTALLATION_ID",
		"OPENAI_API_KEY", "REVIEWER_MODEL", "REVIEWER_MAX_TOKENS",
		"REVIEWER_TEMPERATURE", "REVIEWER_MAX_INLINE", "REVIEWER_MAX_FILES",
		"REVIEWER_MAX_DIFF_BYTES", "REVIEWER_SKIP_DRAFT", "REVIEWER_POST_SUMMARY",
		"REVIEWER_PRIORITIES", "REVIEWER_LOGIN",
	}
	saved := map[string]string{}
	for _, k := range clear {
		saved[k] = os.Getenv(k)
		os.Unsetenv(k)
	}
	defer func() {
		for k, v := range saved {
			if v != "" {
				os.Setenv(k, v)
			}
		}
	}()

	if _, err := FromEnv(); err == nil {
		t.Fatal("expected error when GITHUB_APP_ID is missing")
	}

	os.Setenv("GITHUB_APP_ID", "12345")
	if _, err := FromEnv(); err == nil {
		t.Fatal("expected error when GITHUB_APP_PRIVATE_KEY is missing")
	}

	os.Setenv("GITHUB_APP_PRIVATE_KEY", "-----BEGIN RSA PRIVATE KEY-----\nfake\n-----END RSA PRIVATE KEY-----")
	if _, err := FromEnv(); err == nil {
		t.Fatal("expected error when GITHUB_INSTALLATION_ID is missing")
	}

	os.Setenv("GITHUB_INSTALLATION_ID", "67890")
	if _, err := FromEnv(); err == nil {
		t.Fatal("expected error when OPENAI_API_KEY is missing")
	}

	os.Setenv("OPENAI_API_KEY", "sk-test")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.GitHubAppID != 12345 {
		t.Errorf("GitHubAppID = %d, want 12345", cfg.GitHubAppID)
	}
	if cfg.GitHubInstallationID != 67890 {
		t.Errorf("GitHubInstallationID = %d, want 67890", cfg.GitHubInstallationID)
	}
	if cfg.Model != "gpt-5.1" {
		t.Errorf("Model default = %q, want gpt-5.1", cfg.Model)
	}
	if cfg.MaxInlineComments != 20 {
		t.Errorf("MaxInlineComments default = %d, want 20", cfg.MaxInlineComments)
	}
	if !cfg.SkipDraftPRs {
		t.Error("SkipDraftPRs default should be true")
	}
}

func TestFromEnv_Overrides(t *testing.T) {
	os.Setenv("GITHUB_APP_ID", "1")
	os.Setenv("GITHUB_APP_PRIVATE_KEY", "k")
	os.Setenv("GITHUB_INSTALLATION_ID", "2")
	os.Setenv("OPENAI_API_KEY", "k")
	os.Setenv("REVIEWER_MODEL", "gpt-4.1")
	os.Setenv("REVIEWER_MAX_INLINE", "5")
	os.Setenv("REVIEWER_TEMPERATURE", "0.7")
	os.Setenv("REVIEWER_SKIP_DRAFT", "false")
	os.Setenv("REVIEWER_PRIORITIES", "P0,P1")
	defer func() {
		os.Unsetenv("REVIEWER_MODEL")
		os.Unsetenv("REVIEWER_MAX_INLINE")
		os.Unsetenv("REVIEWER_TEMPERATURE")
		os.Unsetenv("REVIEWER_SKIP_DRAFT")
		os.Unsetenv("REVIEWER_PRIORITIES")
	}()

	cfg, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "gpt-4.1" {
		t.Errorf("Model override = %q", cfg.Model)
	}
	if cfg.MaxInlineComments != 5 {
		t.Errorf("MaxInlineComments override = %d", cfg.MaxInlineComments)
	}
	if cfg.Temperature != 0.7 {
		t.Errorf("Temperature override = %f", cfg.Temperature)
	}
	if cfg.SkipDraftPRs {
		t.Error("SkipDraftPRs override should be false")
	}
	if len(cfg.AllowedPriorities) != 2 || cfg.AllowedPriorities[0] != "P0" || cfg.AllowedPriorities[1] != "P1" {
		t.Errorf("AllowedPriorities = %v", cfg.AllowedPriorities)
	}
}
