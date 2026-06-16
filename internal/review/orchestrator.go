// Package review ties everything together: parse the diff, build the prompt,
// call the model, validate its output, and post inline comments.
package review

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/config"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/github"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/llm"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/parser"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/prompts"
)

// GHClient is the small subset of *github.Client the orchestrator needs.
// Extracting it as an interface keeps the orchestrator unit-testable.
type GHClient interface {
	FetchPR(ctx context.Context, owner, repo string, number int) (*github.PR, error)
	PostInlineComment(ctx context.Context, owner, repo string, number int, commitID, path string, line int, body string) error
	PostSummary(ctx context.Context, owner, repo string, number int, body string) error
}

// Orchestrator is the main review loop. One instance is created per PR.
type Orchestrator struct {
	cfg      *config.Config
	gh       GHClient
	provider llm.Provider
	logger   *log.Logger
}

// New builds an Orchestrator from already-initialised dependencies.
func New(cfg *config.Config, gh GHClient, provider llm.Provider, logger *log.Logger) *Orchestrator {
	if logger == nil {
		logger = log.Default()
	}
	return &Orchestrator{cfg: cfg, gh: gh, provider: provider, logger: logger}
}

// Result summarises what one review run produced.
type Result struct {
	PRNumber        int
	CommentsPosted  int
	CommentsSkipped int
	Summary         string
}

// Run executes the full review pipeline for one PR.
func (o *Orchestrator) Run(ctx context.Context, owner, repo string, number int) (*Result, error) {
	pr, err := o.gh.FetchPR(ctx, owner, repo, number)
	if err != nil {
		return nil, fmt.Errorf("fetch PR: %w", err)
	}
	if o.cfg.SkipDraftPRs && pr.IsDraft {
		o.logger.Printf("PR #%d is a draft, skipping per policy", number)
		return &Result{PRNumber: number, Summary: "skipped (draft)"}, nil
	}
	if len(pr.Files) == 0 {
		o.logger.Printf("PR #%d has no files, skipping", number)
		return &Result{PRNumber: number, Summary: "skipped (no files)"}, nil
	}

	// Parse all files; skip ones with no patch (e.g. binary or empty).
	diffs := make([]*parser.FileDiff, 0, len(pr.Files))
	for _, f := range pr.Files {
		if len(f.Patch) == 0 {
			continue
		}
		if len(f.Patch) > o.cfg.MaxDiffBytesPerFile {
			o.logger.Printf("Skipping %s: diff %d bytes exceeds limit %d", f.Path, len(f.Patch), o.cfg.MaxDiffBytesPerFile)
			continue
		}
		if len(diffs) >= o.cfg.MaxFilesToReview {
			o.logger.Printf("Hit MaxFilesToReview=%d, skipping remaining files", o.cfg.MaxFilesToReview)
			break
		}
		fd, err := parser.Parse(f.Path, f.SHA, f.Status, f.Additions, f.Deletions, f.Patch)
		if err != nil {
			o.logger.Printf("Skipping %s: %v", f.Path, err)
			continue
		}
		diffs = append(diffs, fd)
	}
	if len(diffs) == 0 {
		o.logger.Printf("PR #%d: no parseable diffs, skipping", number)
		return &Result{PRNumber: number, Summary: "skipped (no parseable diffs)"}, nil
	}

	// Build prompt, call model.
	system := prompts.SystemPrompt
	user := prompts.BuildUserPrompt(pr, diffs)
	resp, err := o.provider.Review(ctx, llm.ReviewRequest{
		SystemPrompt: system,
		UserPrompt:   user,
		Model:        o.cfg.Model,
		MaxTokens:    o.cfg.MaxTokens,
		Temperature:  o.cfg.Temperature,
	})
	if err != nil {
		return nil, fmt.Errorf("model call: %w", err)
	}

	// Validate and post inline comments.
	res := &Result{PRNumber: number, Summary: resp.Summary}
	diffByPath := make(map[string]*parser.FileDiff, len(diffs))
	for _, d := range diffs {
		diffByPath[d.Path] = d
	}
	allowedPriority := make(map[string]bool, len(o.cfg.AllowedPriorities))
	for _, p := range o.cfg.AllowedPriorities {
		allowedPriority[strings.TrimSpace(strings.ToUpper(p))] = true
	}

	posted := 0
	for _, c := range resp.Comments {
		if posted >= o.cfg.MaxInlineComments {
			o.logger.Printf("Hit MaxInlineComments=%d, dropping remaining", o.cfg.MaxInlineComments)
			break
		}
		if !allowedPriority[strings.ToUpper(c.Priority)] {
			res.CommentsSkipped++
			o.logger.Printf("Skipping %s:%d: priority %q not allowed", c.Path, c.Line, c.Priority)
			continue
		}
		if c.Side == "" {
			c.Side = "RIGHT"
		}
		if c.Side != "RIGHT" {
			res.CommentsSkipped++
			o.logger.Printf("Skipping %s:%d: only RIGHT side is supported", c.Path, c.Line)
			continue
		}
		fd, ok := diffByPath[c.Path]
		if !ok {
			res.CommentsSkipped++
			o.logger.Printf("Skipping %s:%d: path not in diff", c.Path, c.Line)
			continue
		}
		if err := fd.ValidateInlineAnchor(c.Line); err != nil {
			res.CommentsSkipped++
			o.logger.Printf("Skipping %s:%d: %v", c.Path, c.Line, err)
			continue
		}
		body := formatCommentBody(c)
		if err := o.gh.PostInlineComment(ctx, owner, repo, number, pr.HeadSHA, c.Path, c.Line, body); err != nil {
			res.CommentsSkipped++
			o.logger.Printf("Failed to post %s:%d: %v", c.Path, c.Line, err)
			continue
		}
		posted++
		res.CommentsPosted++
	}
	res.CommentsPosted = posted

	// Optionally post a top-level summary.
	if o.cfg.PostSummaryComment && strings.TrimSpace(resp.Summary) != "" {
		body := fmt.Sprintf("### %s code review\n\n%s\n\n_Posted by `code-reviewer-bot` (model: `%s`)._",
			o.provider.Name(), resp.Summary, o.cfg.Model)
		if err := o.gh.PostSummary(ctx, owner, repo, number, body); err != nil {
			o.logger.Printf("Failed to post summary: %v", err)
		}
	}

	o.logger.Printf("PR #%d: posted %d, skipped %d", number, res.CommentsPosted, res.CommentsSkipped)
	return res, nil
}

func formatCommentBody(c llm.InlineComment) string {
	priority := strings.ToUpper(c.Priority)
	if priority == "" {
		priority = "P3"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "**%s — %s**\n\n%s", priority, c.Title, c.Body)
	return sb.String()
}
