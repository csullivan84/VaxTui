package claudetool

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestShelleyEnvEnviron(t *testing.T) {
	e := ShelleyEnv{
		ConversationID:       "conv1",
		ConversationSlug:     "happy-otter",
		ParentConversationID: "parent1",
		Model:                "claude",
		UserEmail:            "a@b.com",
		Port:                 8123,
		Socket:               "/run/shelley.sock",
	}
	got := e.Environ("") // no cwd -> no SHELLEY_CWD / SHELLEY_GIT_ROOT
	want := []string{
		"SHELLEY_CONVERSATION_ID=conv1",
		"SHELLEY_CONVERSATION_SLUG=happy-otter",
		"SHELLEY_PARENT_CONVERSATION_ID=parent1",
		"SHELLEY_MODEL=claude",
		"SHELLEY_USER_EMAIL=a@b.com",
		"SHELLEY_PORT=8123",
		"SHELLEY_URL=http://localhost:8123",
		"SHELLEY_SOCKET=/run/shelley.sock",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Environ() = %v, want %v", got, want)
	}
}

func TestShelleyEnvOmitsEmpty(t *testing.T) {
	got := ShelleyEnv{ConversationID: "x"}.Environ("")
	if !slices.Equal(got, []string{"SHELLEY_CONVERSATION_ID=x"}) {
		t.Fatalf("expected only conversation id, got %v", got)
	}
}

func TestShelleyEnvCwdAndGitRoot(t *testing.T) {
	// Use the repo itself as a known git worktree.
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("not in a git repo: %v", err)
	}
	dir := strings.TrimSpace(string(root))
	got := ShelleyEnv{}.Environ(dir)
	if !slices.Contains(got, "SHELLEY_CWD="+dir) {
		t.Errorf("missing SHELLEY_CWD=%s in %v", dir, got)
	}
	if !slices.Contains(got, "SHELLEY_GIT_ROOT="+dir) {
		t.Errorf("missing SHELLEY_GIT_ROOT=%s in %v", dir, got)
	}
}

func TestStripShelleyEnv(t *testing.T) {
	in := []string{
		"PATH=/bin",
		"SHELLEY_CONVERSATION_ID=old",
		"SHELLEY_URL=http://localhost:1",
		"HOME=/root",
		"SHELLEY_GIT_ROOT=/x",
		"SHELLEY_SOCKET=/old.sock",
	}
	got := stripShelleyEnv(slices.Clone(in))
	want := []string{"PATH=/bin", "HOME=/root"}
	if !slices.Equal(got, want) {
		t.Fatalf("stripShelleyEnv = %v, want %v", got, want)
	}
}

// The marker for a captured secret tells the agent to run `shelley secret
// ID`: the running build's directory comes first on the bash tool's PATH,
// through its login shell, so that command reaches this Shelley.
func TestBashFindsRunningShelley(t *testing.T) {
	bin := t.TempDir()
	stub := filepath.Join(bin, "shelley")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho stub\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tool := (&BashTool{WorkingDir: NewMutableWorkingDir(t.TempDir()), Env: ShelleyEnv{BinDir: bin}}).Tool()
	out := tool.Run(t.Context(), json.RawMessage(`{"command":"command -v shelley && shelley"}`))
	if out.Error != nil {
		t.Fatal(out.Error)
	}
	if got, want := out.LLMContent[0].Text, stub+"\nstub\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// BinDir goes ahead of the server's PATH; with no PATH of the server's, the
// shell keeps its default search path, never one that holds the current
// directory as an empty entry.
func TestShelleyEnvPathOnlyWithServerPath(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	if got := (ShelleyEnv{BinDir: "/opt/shelley"}).Environ(""); !slices.Equal(got, []string{"PATH=/opt/shelley:/usr/bin"}) {
		t.Fatalf("with PATH: %v", got)
	}
	t.Setenv("PATH", "")
	if got := (ShelleyEnv{BinDir: "/opt/shelley"}).Environ(""); len(got) != 0 {
		t.Fatalf("with an empty PATH: %v", got)
	}
}
