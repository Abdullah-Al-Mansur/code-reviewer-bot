package llm

import (
	"context"
	"encoding/json"
	"testing"
)

// fakeProvider is a hand-rolled stand-in to test the orchestrator's call site
// without touching the network.
type fakeProvider struct {
	resp *Response
	err  error
	name string
}

func (f *fakeProvider) Name() string { return f.name }
func (f *fakeProvider) Review(ctx context.Context, req ReviewRequest) (*Response, error) {
	return f.resp, f.err
}

func TestNew_UnknownBackend(t *testing.T) {
	if _, err := New("not-a-real-backend", "key"); err == nil {
		t.Error("expected error for unknown backend")
	}
}

// TestResponse_RoundTrip ensures the JSON the model emits round-trips
// through the Response struct.
func TestResponse_RoundTrip(t *testing.T) {
	in := Response{
		Summary: "Looks good overall.",
		Comments: []InlineComment{
			{Path: "a.go", Line: 10, Side: "RIGHT", Priority: "P1", Title: "Bug", Body: "fix me"},
		},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Response
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Summary != in.Summary || len(out.Comments) != 1 ||
		out.Comments[0].Path != "a.go" || out.Comments[0].Line != 10 {
		t.Errorf("round-trip mismatch: %+v", out)
	}
}
