package prompts

import (
	"strings"
	"testing"

	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/github"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/parser"
)

func TestBuildUserPrompt_IncludesHeaderAndDiff(t *testing.T) {
	fd, _ := parser.Parse("foo.go", "s", "modified", 1, 0, "@@ -1 +1,2 @@\n+x\n")
	pr := &github.PR{
		Number:  7,
		Title:   "Add x",
		Author:  "alice",
		BaseRef: "main",
		HeadRef: "feat",
	}
	out := BuildUserPrompt(pr, []*parser.FileDiff{fd})
	for _, want := range []string{
		"PR #7: Add x",
		"@alice",
		"foo.go",
		"+x",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("prompt missing %q\n--- output ---\n%s", want, out)
		}
	}
}
