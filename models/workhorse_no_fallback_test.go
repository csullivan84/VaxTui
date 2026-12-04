package models

import (
	"errors"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
)

func TestGetWorkhorseServiceNoFallback(t *testing.T) {
	for _, tc := range []struct {
		name         string
		conversation string
		workhorse    string
		requestError error
	}{
		{name: "selected workhorse", conversation: "gpt-6-sol", workhorse: "gpt-6-luna"},
		{name: "workhorse conversation", conversation: "gpt-6-luna", workhorse: "gpt-6-luna"},
		{name: "request failure", conversation: "gpt-6-sol", workhorse: "gpt-6-luna", requestError: errors.New("workhorse unavailable")},
		{name: "missing workhorse", conversation: "gpt-6-sol"},
		{name: "unknown conversation", conversation: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primary := &recordingService{provider: "openai", err: tc.requestError}
			conversation := &recordingService{provider: "openai"}
			built := []Built{{ID: "gpt-6-sol", Provider: ProviderOpenAI, Service: conversation}}
			if tc.workhorse != "" {
				built = append(built, Built{ID: tc.workhorse, Provider: ProviderOpenAI, Service: primary})
			}
			manager := newWorkhorseManager(t, built...)
			service, err := manager.GetWorkhorseServiceNoFallback(tc.conversation)
			if tc.workhorse == "" {
				if err == nil {
					t.Fatal("accepted missing workhorse")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				_, err = service.Do(t.Context(), &llm.Request{ThinkingLevel: llm.ThinkingLevelHigh})
				if !errors.Is(err, tc.requestError) || primary.calls != 1 {
					t.Fatalf("request = %v, calls = %d; want %v, 1", err, primary.calls, tc.requestError)
				}
				if primary.request.ThinkingLevel != llm.ThinkingLevelHigh {
					t.Fatalf("strict selection changed caller effort: %v", primary.request.ThinkingLevel)
				}
			}
			if conversation.calls != 0 {
				t.Fatalf("conversation model called %d times", conversation.calls)
			}
		})
	}
}

// Chapters and suggestions follow the background_model setting when it is
// set, and the automatic cheap workhorse when it is not.
func TestGetWorkhorseServiceNoFallbackUsesBackgroundModel(t *testing.T) {
	testDB, err := db.New(db.Config{DSN: t.TempDir() + "/test.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer testDB.Close()
	if err := testDB.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	conversation := &recordingService{provider: "anthropic"}
	haiku := &recordingService{provider: "anthropic"}
	luna := &recordingService{provider: "openai"}
	manager, err := NewManager(&Config{DB: testDB, Models: []Built{
		{ID: "claude-opus-5", Provider: ProviderAnthropic, Service: conversation},
		{ID: "claude-haiku-5.5", Provider: ProviderAnthropic, ReleaseDate: "2026-10-07", Service: haiku},
		{ID: "gpt-5.7-luna", Provider: ProviderOpenAI, ReleaseDate: "2026-08-15", Service: luna},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ask := func() {
		t.Helper()
		service, err := manager.GetWorkhorseServiceNoFallback("claude-opus-5")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Do(t.Context(), &llm.Request{}); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	if haiku.calls != 1 || luna.calls != 0 {
		t.Fatalf("automatic: haiku calls = %d, luna calls = %d; want 1, 0", haiku.calls, luna.calls)
	}
	if err := testDB.SetSetting(t.Context(), BackgroundModelSettingKey, "gpt-5.7-luna"); err != nil {
		t.Fatal(err)
	}
	ask()
	if haiku.calls != 1 || luna.calls != 1 {
		t.Fatalf("background_model set: haiku calls = %d, luna calls = %d; want 1, 1", haiku.calls, luna.calls)
	}
	if conversation.calls != 0 {
		t.Fatalf("conversation model called %d times", conversation.calls)
	}
}
