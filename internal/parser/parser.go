// Package parser turns a unified diff string from the GitHub API into a
// structured representation we can feed to an LLM and validate inline-comment
// anchors against.
package parser

import (
	"bufio"
	"fmt"
	"strings"
)

// FileDiff is the parsed representation of one file's diff.
type FileDiff struct {
	Path      string
	SHA       string
	Status    string // "added" | "modified" | "removed" | "renamed"
	Additions int
	Deletions int
	Hunks     []Hunk
}

// Hunk is one `@@ ... @@` block within a file's diff.
//
// OldStart / OldLineCount are the values from the hunk header (e.g.
// "@@ -10,7" → OldStart=10, OldLineCount=7). newOld and newNew are running
// counters used to compute per-line numbers as we walk the lines.
type Hunk struct {
	OldStart     int
	OldLineCount int
	NewStart     int
	NewLineCount int

	// Lines is the per-line content, tagged with the side it belongs to.
	Lines []DiffLine

	// running counters (not exported)
	oldCur int
	newCur int
}

// DiffLine represents one line in a hunk, with enough info to translate
// between left (old) and right (new) line numbers.
type DiffLine struct {
	Kind    string // "context" | "add" | "del"
	Content string
	OldLine int // 0 if N/A
	NewLine int // 0 if N/A
}

// Parse converts a single-file patch string (the `patch` field from
// `GET /repos/{owner}/{repo}/pulls/{n}/files`) into a FileDiff. It returns
// an error if the patch is empty.
func Parse(path, sha, status string, additions, deletions int, patch string) (*FileDiff, error) {
	patch = strings.TrimRight(patch, "\n")
	if patch == "" {
		return nil, fmt.Errorf("empty patch for %s", path)
	}

	fd := &FileDiff{
		Path:      path,
		SHA:       sha,
		Status:    status,
		Additions: additions,
		Deletions: deletions,
	}

	scanner := bufio.NewScanner(strings.NewReader(patch))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1 MiB per line, just in case

	var cur *Hunk
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "@@"):
			h, err := parseHunkHeader(line)
			if err != nil {
				return nil, fmt.Errorf("parse hunk header in %s: %w", path, err)
			}
			fd.Hunks = append(fd.Hunks, h)
			cur = &fd.Hunks[len(fd.Hunks)-1]
		case cur == nil:
			// File-header lines like "diff --git ..." or "+++ ..." — skip.
			continue
		case strings.HasPrefix(line, "+"):
			cur.Lines = append(cur.Lines, DiffLine{
				Kind:    "add",
				Content: strings.TrimPrefix(line, "+"),
				OldLine: 0,
				NewLine: cur.newCur,
			})
			cur.newCur++
		case strings.HasPrefix(line, "-"):
			cur.Lines = append(cur.Lines, DiffLine{
				Kind:    "del",
				Content: strings.TrimPrefix(line, "-"),
				OldLine: cur.oldCur,
				NewLine: 0,
			})
			cur.oldCur++
		case strings.HasPrefix(line, " "):
			cur.Lines = append(cur.Lines, DiffLine{
				Kind:    "context",
				Content: strings.TrimPrefix(line, " "),
				OldLine: cur.oldCur,
				NewLine: cur.newCur,
			})
			cur.oldCur++
			cur.newCur++
		default:
			// "\ No newline at end of file" — ignore
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", path, err)
	}
	return fd, nil
}

// parseHunkHeader parses a line like
//
//	@@ -10,7 +10,9 @@ optional section header
func parseHunkHeader(s string) (Hunk, error) {
	s = strings.TrimPrefix(s, "@@")
	// Take the first space-separated chunk ("-10,7 +10,9") and ignore the
	// optional section header that comes after.
	end := strings.Index(s, "@@")
	if end < 0 {
		return Hunk{}, fmt.Errorf("malformed hunk header: %q", s)
	}
	body := strings.TrimSpace(s[:end])
	parts := strings.Fields(body)
	if len(parts) < 2 {
		return Hunk{}, fmt.Errorf("malformed hunk body: %q", body)
	}

	oldStart, oldLines, err := parseRange(parts[0])
	if err != nil {
		return Hunk{}, fmt.Errorf("old range: %w", err)
	}
	newStart, newLines, err := parseRange(parts[1])
	if err != nil {
		return Hunk{}, fmt.Errorf("new range: %w", err)
	}
	return Hunk{
		OldStart:     oldStart,
		OldLineCount: oldLines,
		NewStart:     newStart,
		NewLineCount: newLines,
		oldCur:       oldStart,
		newCur:       newStart,
	}, nil
}

// parseRange parses "-10,7" or "-10" into (start, count). An omitted count
// means 1.
func parseRange(s string) (int, int, error) {
	s = strings.TrimPrefix(s, "-")
	s = strings.TrimPrefix(s, "+")
	parts := strings.SplitN(s, ",", 2)
	start, err := atoi(parts[0])
	if err != nil {
		return 0, 0, err
	}
	lines := 1
	if len(parts) == 2 {
		lines, err = atoi(parts[1])
		if err != nil {
			return 0, 0, err
		}
	}
	return start, lines, nil
}

func atoi(s string) (int, error) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a number: %q", s)
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

// IsAddedLine returns true if the given 1-based new-file line is a "+" line
// (not a context line). This is the set of lines GitHub will accept inline
// review comments on for the RIGHT side.
func (fd *FileDiff) IsAddedLine(line int) bool {
	for _, h := range fd.Hunks {
		for _, l := range h.Lines {
			if l.NewLine == line && l.Kind == "add" {
				return true
			}
		}
	}
	return false
}

// ValidateInlineAnchor returns nil if (line) corresponds to an added line in
// the file diff. The LLM is asked to anchor to "+" lines only — context
// lines and deletions can't be commented on with the inline review API.
func (fd *FileDiff) ValidateInlineAnchor(line int) error {
	if line <= 0 {
		return fmt.Errorf("line must be > 0")
	}
	if !fd.IsAddedLine(line) {
		return fmt.Errorf("line %d is not an added (RIGHT) line", line)
	}
	return nil
}
