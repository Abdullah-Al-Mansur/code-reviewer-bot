package parser

import (
	"testing"
)

const samplePatch = `--- a/internal/foo.go
+++ b/internal/foo.go
@@ -1,5 +1,7 @@
 package foo

 func Bar() {
+	x := 1
+	y := x + 2
 	return
 }
@@ -20,3 +22,5 @@ func Baz() {
 	println("a")
 	println("b")
+	println("c")
+	println("d")
 }
`

func TestParse_BasicHunk(t *testing.T) {
	fd, err := Parse("internal/foo.go", "abc123", "modified", 4, 0, samplePatch)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if fd.Path != "internal/foo.go" {
		t.Errorf("path = %q, want internal/foo.go", fd.Path)
	}
	if len(fd.Hunks) != 2 {
		t.Fatalf("hunks = %d, want 2", len(fd.Hunks))
	}

	h0 := fd.Hunks[0]
	if h0.NewStart != 1 {
		t.Errorf("h0.NewStart = %d, want 1", h0.NewStart)
	}
	if h0.NewLineCount != 7 {
		t.Errorf("h0.NewLineCount = %d, want 7", h0.NewLineCount)
	}

	// Find the `x := 1` add line.
	var added []DiffLine
	for _, l := range h0.Lines {
		if l.Kind == "add" {
			added = append(added, l)
		}
	}
	if len(added) != 2 {
		t.Fatalf("h0 added lines = %d, want 2", len(added))
	}
	if added[0].NewLine != 3 {
		t.Errorf("first add NewLine = %d, want 3 (after 2 context lines: 'package foo' and 'func Bar() {')", added[0].NewLine)
	}
	if added[0].Content != "\tx := 1" {
		t.Errorf("first add content = %q, want %q", added[0].Content, "\tx := 1")
	}
}

func TestIsAddedLine(t *testing.T) {
	fd, err := Parse("a.go", "s", "modified", 1, 0, "@@ -1 +1,2 @@\n+x\n")
	if err != nil {
		t.Fatal(err)
	}
	if !fd.IsAddedLine(1) {
		t.Error("line 1 should be added")
	}
	if fd.IsAddedLine(2) {
		t.Error("line 2 should NOT be added (context/end)")
	}
}

func TestValidateInlineAnchor(t *testing.T) {
	fd, _ := Parse("a.go", "s", "modified", 1, 0, "@@ -1 +1,2 @@\n+x\n")
	if err := fd.ValidateInlineAnchor(1); err != nil {
		t.Errorf("line 1 should validate: %v", err)
	}
	if err := fd.ValidateInlineAnchor(0); err == nil {
		t.Error("line 0 should fail validation")
	}
	if err := fd.ValidateInlineAnchor(99); err == nil {
		t.Error("line 99 should fail validation (not added)")
	}
}

func TestParse_EmptyPatchErrors(t *testing.T) {
	if _, err := Parse("a.go", "s", "modified", 0, 0, ""); err == nil {
		t.Error("empty patch should return an error")
	}
}

func TestParseHunkHeader_NoCount(t *testing.T) {
	h, err := parseHunkHeader("@@ -1 +1 @@")
	if err != nil {
		t.Fatal(err)
	}
	if h.OldStart != 1 || h.NewStart != 1 || h.OldLineCount != 1 || h.NewLineCount != 1 {
		t.Errorf("got %+v", h)
	}
}
