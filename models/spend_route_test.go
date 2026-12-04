package models

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shelley.exe.dev/llm"
	"shelley.exe.dev/llm/oai"
)

// A chat-completions route that reports no cost, like the OpenRouter route
// onboarding sets up, is priced by models.dev: by the model the reply names,
// or by the route's wire model when the reply names none. The route's own id
// (a custom or saved-provider id) is never a price key.
func TestDailySpendPricesChatCompletionsRoutes(t *testing.T) {
	for _, tc := range []struct{ name, replyModel string }{
		{"reply names the model", "claude-sonnet-4-5-20250929"},
		{"reply names no model", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"id":"x","object":"chat.completion","model":"` + tc.replyModel + `",
					"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],
					"usage":{"prompt_tokens":1000000,"completion_tokens":0,"total_tokens":1000000}}`))
			}))
			defer srv.Close()
			database := newSpendDB(t)
			manager, err := NewManager(&Config{DB: database, Models: []Built{{
				ID:           "provider:d29yaw==:Y2xhdWRl",
				Provider:     ProviderOpenAI,
				APIModelName: "claude-sonnet-4-5-20250929",
				BaseURL:      srv.URL,
				APIType:      APITypeOpenAIChat,
				Service: &oai.Service{
					APIKey:   "k",
					Model:    oai.Model{ModelName: "claude-sonnet-4-5-20250929", URL: srv.URL},
					ModelURL: srv.URL,
					Backoff:  []time.Duration{},
				},
			}}})
			if err != nil {
				t.Fatal(err)
			}
			svc, err := manager.GetService("provider:d29yaw==:Y2xhdWRl")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Do(t.Context(), &llm.Request{Messages: []llm.Message{llm.UserStringMessage("hi")}}); err != nil {
				t.Fatal(err)
			}
			// A million input tokens of Sonnet 4.5 is $3.
			if s, _ := manager.SpendStatus(); s.SpentUSD < 2.99 || s.SpentUSD > 3.01 {
				t.Fatalf("spent = %v, want an estimated $3.00", s.SpentUSD)
			}
		})
	}
}

// warmOnly warms the cache and reports usage whose reply names no model.
type warmOnly struct {
	recordingService
	usage llm.Usage
}

func (w *warmOnly) CacheTTL() time.Duration { return time.Minute }
func (w *warmOnly) WarmCache(context.Context, *llm.Request) (llm.Usage, error) {
	return w.usage, nil
}

// A cache warm whose reply names no model is priced by the route's wire
// model, not the route id.
func TestDailySpendPricesCacheWarmsByWireModel(t *testing.T) {
	database := newSpendDB(t)
	manager, err := NewManager(&Config{DB: database, Models: []Built{{
		ID:           "provider:d29yaw==:Y2xhdWRl",
		Provider:     ProviderAnthropic,
		APIModelName: "claude-sonnet-4-5-20250929",
		BaseURL:      "https://api.anthropic.com",
		Service:      &warmOnly{usage: llm.Usage{InputTokens: 1_000_000}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := manager.GetService("provider:d29yaw==:Y2xhdWRl")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := llm.WarmCache(t.Context(), svc, &llm.Request{}); err != nil {
		t.Fatal(err)
	}
	if s, _ := manager.SpendStatus(); s.SpentUSD < 2.99 || s.SpentUSD > 3.01 {
		t.Fatalf("spent = %v, want an estimated $3.00", s.SpentUSD)
	}
}
