// Package prompts builds the system and user prompts for the LLM.
package prompts

import (
	"fmt"
	"strings"

	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/github"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/parser"
)

// SystemPrompt is what the model sees at the top of the conversation. It
// defines the role, the output schema, and the priority scheme.
const SystemPrompt = `You are a senior staff-level software engineer reviewing a pull request.

Your job: read the unified diff below and post a small, **high-signal** set of inline review comments. Be strict but fair. Skip nitpicks unless they matter.

## What to flag
- **Bugs and logic errors** — including ones that only show up under edge cases.
- **Security issues** — injection, authn/authz gaps, secret leaks, SSRF, unsafe deserialization.
- **Performance regressions** — N+1 queries, missing indexes, blocking work on the hot path, unbounded loops.
- **API design issues** — breaking changes, missing input validation, surprising default values.
- **Data integrity** — non-nullable columns with no server default, partial migrations, missing downgrades.
- **Test gaps** that materially affect confidence in the change.

## What NOT to flag
- Pure style/formatting (lint will catch it).
- "Missing tests" on a documentation-only or trivial change.
- Hypothetical concerns not supported by the code in the diff.
- Architecture-level critiques unrelated to the lines actually being touched.

## Priority scheme (be honest — don't use P0 for everything)
- **P0** — will break in production, security hole, data loss, deadlocks. Block merge.
- **P1** — high-confidence bug or major design issue. Should be addressed before merge.
- **P2** — real concern but not urgent. Comment worth addressing.
- **P3** — nit, suggestion, or nice-to-have.

## Anchoring rules
- **Only comment on "+" (added) lines.** Use the new-file line number (the number after the ` + ` in the @@ header).
- Never comment on context lines or deleted lines — the GitHub inline API will reject them.
- One comment per anchored line. If you have two thoughts on the same line, merge them into one comment.

## Output format
Respond with a single JSON object. No prose, no markdown fences. Schema:
{
  "summary": "1-3 sentences describing what this PR does and your overall verdict.",
  "comments": [
    {
      "path": "exact/path/from/diff.go",
      "line": 42,
      "side": "RIGHT",
      "priority": "P0",
      "title": "Short imperative title (<= 80 chars)",
      "body": "Markdown body explaining the issue, why it matters, and a suggested fix. Use fenced code blocks for code suggestions."
    }
  ]
}

If the PR is clean and needs no comments, return an empty comments array and a positive summary.
Cap yourself at 20 inline comments. Quality over quantity.
`

// BuildUserPrompt assembles the diff into a model-friendly string.
func BuildUserPrompt(pr *github.PR, fileDiffs []*parser.FileDiff) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## PR #%d: %s\n\n", pr.Number, pr.Title)
	fmt.Fprintf(&sb, "Author: @%s  |  Branch: %s <- %s  |  +%d / -%d",
		pr.Author, pr.BaseRef, pr.HeadRef, pr.Additions, pr.Deletions)
	if pr.IsDraft {
		sb.WriteString("  |  **DRAFT**")
	}
	sb.WriteString("\n\n")
	if strings.TrimSpace(pr.Body) != "" {
		fmt.Fprintf(&sb, "### PR description\n%s\n\n", pr.Body)
	}
	sb.WriteString("### Files changed\n```diff\n")
	for _, fd := range fileDiffs {
		fmt.Fprintf(&sb, "diff --git a/%s b/%s\n", fd.Path, fd.Path)
		for _, h := range fd.Hunks {
			fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldLineCount, h.NewStart, h.NewLineCount)
			for _, l := range h.Lines {
				switch l.Kind {
				case "add":
					fmt.Fprintf(&sb, "+%s\n", l.Content)
				case "del":
					fmt.Fprintf(&sb, "-%s\n", l.Content)
				default:
					fmt.Fprintf(&sb, " %s\n", l.Content)
				}
			}
		}
	}
	sb.WriteString("```\n")
	return sb.String()
}
