// Command reviewer is the entrypoint for the GitHub Action.
//
// Two run modes:
//  1. Action mode (default): reads GITHUB_EVENT_PATH and other env vars that
//     GitHub Actions injects, filters on the trigger (review_requested with
//     the configured reviewer), and runs the review.
//  2. CLI mode: `reviewer pr <owner> <repo> <number>` — useful for testing
//     and for running the same binary on a developer laptop.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/config"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/github"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/llm"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/review"
)

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch os.Args[1] {
		case "pr":
			if err := runCLI(os.Args[2:]); err != nil {
				log.Fatalf("cli: %v", err)
			}
			return
		case "event":
			if err := runFromEventFile(os.Args[2:]); err != nil {
				log.Fatalf("event: %v", err)
			}
			return
		}
	}
	if err := runFromEnv(); err != nil {
		log.Fatalf("reviewer: %v", err)
	}
}

// runFromEnv is the default Action path. It uses the env vars GitHub sets
// (GITHUB_EVENT_PATH, GITHUB_REPOSITORY, GITHUB_EVENT_NAME) to figure out
// what to do.
func runFromEnv() error {
	eventName := os.Getenv("GITHUB_EVENT_NAME")
	if eventName == "" {
		return errors.New("GITHUB_EVENT_NAME not set — are you running this inside a GitHub Action?")
	}
	repo := os.Getenv("GITHUB_REPOSITORY")
	if repo == "" {
		return errors.New("GITHUB_REPOSITORY not set")
	}
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 {
		return fmt.Errorf("malformed GITHUB_REPOSITORY %q", repo)
	}
	owner, name := parts[0], parts[1]

	eventPath := os.Getenv("GITHUB_EVENT_PATH")
	if eventPath == "" {
		return errors.New("GITHUB_EVENT_PATH not set")
	}

	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}

	ghc, err := github.NewClient(cfg.GitHubAppID, cfg.GitHubInstallationID, cfg.GitHubAppPrivateKey)
	if err != nil {
		return err
	}

	switch eventName {
	case "pull_request_review_requested":
		var ev PRReviewRequestedEvent
		if err := loadJSON(eventPath, &ev); err != nil {
			return err
		}
		// Filter: only review if the requested reviewer is the configured login.
		if cfg.ReviewerLogin != "" && ev.RequestedReviewer.Login != cfg.ReviewerLogin {
			log.Printf("skipping: requested reviewer %q does not match REVIEWER_LOGIN %q",
				ev.RequestedReviewer.Login, cfg.ReviewerLogin)
			return nil
		}
		log.Printf("reviewing PR #%d in %s (requested by %s)", ev.PullRequest.Number, repo, ev.RequestedReviewer.Login)
		return runReview(cfg, ghc, owner, name, ev.PullRequest.Number)
	case "ping":
		log.Print("ping event received, nothing to do")
		return nil
	default:
		log.Printf("ignoring event type %q", eventName)
		return nil
	}
}

// runFromEventFile is a developer convenience: read the same JSON the
// Action would receive, without all the other Action env vars.
func runFromEventFile(args []string) error {
	fs := flag.NewFlagSet("event", flag.ExitOnError)
	eventPath := fs.String("event", "", "path to event JSON")
	eventName := fs.String("name", "", "event name (e.g. pull_request_review_requested)")
	_ = fs.Parse(args)
	if *eventPath == "" || *eventName == "" {
		return errors.New("--event and --name are required")
	}
	os.Setenv("GITHUB_EVENT_PATH", *eventPath)
	os.Setenv("GITHUB_EVENT_NAME", *eventName)
	return runFromEnv()
}

// runCLI is a manual trigger: `reviewer pr alice-labs llm-api 702`.
func runCLI(args []string) error {
	fs := flag.NewFlagSet("pr", flag.ExitOnError)
	_ = fs.Parse(args)
	rest := fs.Args()
	if len(rest) != 3 {
		return errors.New("usage: reviewer pr <owner> <repo> <number>")
	}
	owner, name := rest[0], rest[1]
	num, err := strconv.Atoi(rest[2])
	if err != nil {
		return fmt.Errorf("bad PR number: %w", err)
	}

	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	ghc, err := github.NewClient(cfg.GitHubAppID, cfg.GitHubInstallationID, cfg.GitHubAppPrivateKey)
	if err != nil {
		return err
	}
	return runReview(cfg, ghc, owner, name, num)
}

func runReview(cfg *config.Config, ghc *github.Client, owner, name string, number int) error {
	provider, err := llm.New("openai", cfg.OpenAIAPIKey)
	if err != nil {
		return err
	}
	orch := review.New(cfg, ghc, provider, log.Default())
	ctx := context.Background()
	res, err := orch.Run(ctx, owner, name, number)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
	return nil
}

func loadJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(f).Decode(v)
}

// --- GitHub event shapes (subset) -----------------------------------------

// PRReviewRequestedEvent is the slim subset of `pull_request_review_requested`
// we need. The full event has dozens of fields we don't care about.
type PRReviewRequestedEvent struct {
	Action            string         `json:"action"`
	Number            int            `json:"number"`
	PullRequest       PullRequestRef `json:"pull_request"`
	RequestedReviewer Actor          `json:"requested_reviewer"`
	Repository        Repository     `json:"repository"`
}

type PullRequestRef struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
}

type Actor struct {
	Login string `json:"login"`
}

type Repository struct {
	FullName string `json:"full_name"`
}
