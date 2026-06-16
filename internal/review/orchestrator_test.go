package review

import (
	"context"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/config"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/github"
	"github.com/Abdullah-Al-Mansur/code-reviewer-bot/internal/llm"
)

// fakeProvider is local to the review package because llm.fakeProvider is
// defined in the llm test file and isn't visible from here.
type fakeProvider struct {
	resp *llm.Response
	err  error
	name string
}

func (f *fakeProvider) Name() string { return f.name }
func (f *fakeProvider) Review(ctx context.Context, req llm.ReviewRequest) (*llm.Response, error) {
	return f.resp, f.err
}

// fakeGH is a hand-rolled GitHub client that records every call.
type fakeGH struct {
	pr         *github.PR
	posted     []string
	summaryTxt string
}

func (f *fakeGH) FetchPR(ctx context.Context, owner, repo string, number int) (*github.PR, error) {
	return f.pr, nil
}
func (f *fakeGH) PostInlineComment(ctx context.Context, owner, repo string, number int, commitID, path string, line int, body string) error {
	f.posted = append(f.posted, path+":"+itoa(line))
	return nil
}
func (f *fakeGH) PostSummary(ctx context.Context, owner, repo string, number int, body string) error {
	f.summaryTxt = body
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func baseCfg() *config.Config {
	return &config.Config{
		Model:               "gpt-5.1",
		MaxTokens:           1024,
		Temperature:         0.0,
		MaxInlineComments:   10,
		MaxFilesToReview:    10,
		MaxDiffBytesPerFile: 50_000,
		SkipDraftPRs:        true,
		PostSummaryComment:  true,
		AllowedPriorities:   []string{"P0", "P1", "P2", "P3"},
	}
}

const samplePatch = `--- a/x.go
+++ b/x.go
@@ -1,3 +1,5 @@
 package x
 func F() {
+	a := 1
+	b := 2
 }
`

func TestRun_HappyPath(t *testing.T) {
	gh := &fakeGH{
		pr: &github.PR{
			Number:  42,
			Title:   "Test",
			Author:  "alice",
			BaseRef: "main",
			HeadRef: "feat",
			HeadSHA: "deadbeef",
			Files: []github.FileInfo{{
				Path: "x.go", SHA: "s", Status: "modified", Patch: samplePatch,
			}},
		},
	}
	prov := &fakeProvider{
		name: "fake",
		resp: &llm.Response{
			Summary: "Looks fine.",
			Comments: []llm.InlineComment{
				{Path: "x.go", Line: 4, Side: "RIGHT", Priority: "P1", Title: "Bug", Body: "fix"},
			},
		},
	}
	logger := log.New(os.Stderr, "[test] ", 0)
	o := New(baseCfg(), gh, prov, logger)
	res, err := o.Run(context.Background(), "alice", "repo", 42)
	if err != nil {
		t.Fatal(err)
	}
	if res.CommentsPosted != 1 {
		t.Errorf("posted = %d, want 1", res.CommentsPosted)
	}
	if len(gh.posted) != 1 || gh.posted[0] != "x.go:4" {
		t.Errorf("gh.posted = %v", gh.posted)
	}
	if !strings.Contains(gh.summaryTxt, "Looks fine.") {
		t.Errorf("summary not posted: %q", gh.summaryTxt)
	}
}

func TestRun_SkipsBadAnchor(t *testing.T) {
	gh := &fakeGH{
		pr: &github.PR{
			Number: 42, Title: "T", HeadSHA: "abc",
			Files: []github.FileInfo{{Path: "x.go", Patch: samplePatch}},
		},
	}
	prov := &fakeProvider{
		name: "fake",
		resp: &llm.Response{
			Comments: []llm.InlineComment{
				// Line 99 does not exist in the diff.
				{Path: "x.go", Line: 99, Side: "RIGHT", Priority: "P1", Title: "x", Body: "y"},
				// Anchored on a context line (line 1) — must be rejected.
				{Path: "x.go", Line: 1, Side: "RIGHT", Priority: "P1", Title: "x", Body: "y"},
				// Wrong path.
				{Path: "missing.go", Line: 4, Side: "RIGHT", Priority: "P1", Title: "x", Body: "y"},
				// Disallowed priority.
				{Path: "x.go", Line: 4, Side: "RIGHT", Priority: "P5", Title: "x", Body: "y"},
				// Valid.
				{Path: "x.go", Line: 4, Side: "RIGHT", Priority: "P0", Title: "real", Body: "y"},
			},
		},
	}
	cfg := baseCfg()
	cfg.AllowedPriorities = []string{"P0", "P1", "P2", "P3"}
	o := New(cfg, gh, prov, log.New(os.Stderr, "", 0))
	res, err := o.Run(context.Background(), "a", "b", 42)
	if err != nil {
		t.Fatal(err)
	}
	if res.CommentsPosted != 1 {
		t.Errorf("posted = %d, want 1 (bad anchors should be skipped)", res.CommentsPosted)
	}
	if res.CommentsSkipped != 4 {
		t.Errorf("skipped = %d, want 4", res.CommentsSkipped)
	}
}

func TestRun_SkipsDraft(t *testing.T) {
	gh := &fakeGH{pr: &github.PR{Number: 1, IsDraft: true, Files: []github.FileInfo{{Path: "x", Patch: samplePatch}}}}
	prov := &fakeProvider{name: "fake", resp: &llm.Response{}}
	cfg := baseCfg()
	cfg.SkipDraftPRs = true
	o := New(cfg, gh, prov, log.New(os.Stderr, "", 0))
	res, err := o.Run(context.Background(), "a", "b", 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.CommentsPosted != 0 {
		t.Errorf("expected 0 comments on draft, got %d", res.CommentsPosted)
	}
}

func TestRun_ProviderError(t *testing.T) {
	gh := &fakeGH{pr: &github.PR{Number: 1, Files: []github.FileInfo{{Path: "x", Patch: samplePatch}}}}
	prov := &fakeProvider{name: "fake", err: errFake}
	cfg := baseCfg()
	o := New(cfg, gh, prov, log.New(os.Stderr, "", 0))
	if _, err := o.Run(context.Background(), "a", "b", 1); err == nil {
		t.Error("expected error from provider")
	}
}

type fakeErr struct{}

func (fakeErr) Error() string { return "fake" }

var errFake = fakeErr{}
