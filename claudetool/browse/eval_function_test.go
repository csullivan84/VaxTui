package browse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"shelley.exe.dev/llm"
)

// An eval that yields a function reports that, rather than an empty object,
// and never calls it: reading a click handler must not click.
func TestEvalReportsFunctionValue(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping browser eval test in short mode")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><button onclick="window.clicks = (window.clicks || 0) + 1">Save</button>`)
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	t.Cleanup(cancel)
	tools := NewBrowseTools(ctx, 0)
	t.Cleanup(tools.Close)
	tool := tools.CombinedTool()

	run := func(input string) string {
		t.Helper()
		out := tool.Run(ctx, []byte(input))
		if out.Error != nil {
			if browserUnavailable(out.Error.Error()) {
				t.Skip("Browser automation not available in this environment")
			}
			t.Fatalf("%s: %v", input, out.Error)
		}
		var text strings.Builder
		for _, c := range out.LLMContent {
			if c.Type == llm.ContentTypeText {
				text.WriteString(c.Text)
			}
		}
		return text.String()
	}

	run(fmt.Sprintf(`{"action":"navigate","url":%q}`, server.URL))
	for _, expression := range []string{
		`document.querySelector("button").onclick`,
		`async () => { document.querySelector("button").click(); return window.clicks }`,
	} {
		input := fmt.Sprintf(`{"action":"eval","expression":%q}`, expression)
		if got := run(input); !strings.Contains(got, "returned a function value") {
			t.Errorf("%s: got %q, want the function value reported", expression, got)
		}
	}
	if got := run(`{"action":"eval","expression":"window.clicks ?? 0"}`); got != "<javascript_result>0</javascript_result>" {
		t.Errorf("clicks = %q, want 0: an eval called a function it only returned", got)
	}
	got := run(`{"action":"eval","expression":"(() => { document.querySelector(\"button\").click(); return window.clicks })()"}`)
	if got != "<javascript_result>1</javascript_result>" {
		t.Errorf("an explicitly called function returned %q, want 1", got)
	}
}
