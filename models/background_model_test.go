package models

import (
	"testing"

	"shelley.exe.dev/db"
)

// The background_model setting picks the workhorse for every conversation;
// empty, or a model that is gone, leaves the automatic choice.
func TestBackgroundModelSettingPicksTheWorkhorse(t *testing.T) {
	testDB, err := db.New(db.Config{DSN: t.TempDir() + "/test.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer testDB.Close()
	if err := testDB.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(&Config{DB: testDB, Models: []Built{
		{ID: "claude-opus-5", Provider: ProviderAnthropic},
		{ID: "claude-haiku-5.5", Provider: ProviderAnthropic, ReleaseDate: "2026-10-07"},
		{ID: "gpt-5.7-luna", Provider: ProviderOpenAI, ReleaseDate: "2026-08-15"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := manager.GetWorkhorseModelID("claude-opus-5"); got != "claude-haiku-5.5" {
		t.Fatalf("automatic workhorse = %q, want claude-haiku-5.5", got)
	}
	if err := testDB.SetSetting(t.Context(), BackgroundModelSettingKey, "gpt-5.7-luna"); err != nil {
		t.Fatal(err)
	}
	if got := manager.GetWorkhorseModelID("claude-opus-5"); got != "gpt-5.7-luna" {
		t.Fatalf("workhorse with background_model set = %q, want gpt-5.7-luna", got)
	}
	if got := manager.AutomaticWorkhorseModelID("claude-opus-5"); got != "claude-haiku-5.5" {
		t.Fatalf("automatic choice with the setting on = %q, want claude-haiku-5.5", got)
	}
	if err := testDB.SetSetting(t.Context(), BackgroundModelSettingKey, "removed-model"); err != nil {
		t.Fatal(err)
	}
	if got := manager.GetWorkhorseModelID("claude-opus-5"); got != "claude-haiku-5.5" {
		t.Fatalf("workhorse with a missing background model = %q, want the automatic choice", got)
	}
}
