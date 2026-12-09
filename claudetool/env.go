package claudetool

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"shelley.exe.dev/gitstate"
)

// ShelleyEnv holds the conversation context that Shelley exposes to commands it
// runs as SHELLEY_* environment variables. It is the single source of truth for
// both code paths that run shell commands:
//
//   - the agent's bash tool, and
//   - interactive "!" terminals spawned from the UI (see buildTerminalEnv).
//
// Keeping the logic in one place ensures the same variables are injected
// regardless of who launched the command, so hooks and scripts behave
// identically.
type ShelleyEnv struct {
	// ConversationID is exposed as SHELLEY_CONVERSATION_ID.
	ConversationID string
	// ConversationSlug is exposed as SHELLEY_CONVERSATION_SLUG.
	ConversationSlug string
	// ParentConversationID is a subagent's parent, exposed as
	// SHELLEY_PARENT_CONVERSATION_ID.
	ParentConversationID string
	// Model is exposed as SHELLEY_MODEL.
	Model string
	// UserEmail is the exe.dev auth email, exposed as SHELLEY_USER_EMAIL.
	UserEmail string
	// Port is the TCP port the shelley server listens on locally. When >0,
	// SHELLEY_PORT and SHELLEY_URL (http://localhost:<port>) are exported so
	// scripts on the VM can reach the shelley API without the auth proxy.
	Port int
	// Socket is the shelley server's Unix socket, exposed as SHELLEY_SOCKET
	// so `shelley client` and `shelley mcp` reach this server.
	Socket string
	// WebSocket is the web UI's Unix socket when the server runs with
	// -listen-unix. It is not exported; a read-only bash blocks it.
	WebSocket string
	// BinDir is the directory of the running shelley binary. It goes on
	// PATH before the server's own, so `shelley secret`, `shelley client` and `shelley mcp` run
	// this build, which a host may not have on PATH at all.
	BinDir string
}

// shelleyEnvKeys lists every environment variable name ShelleyEnv may set. We
// strip these from an inherited environment before appending fresh values so a
// stale value from a parent process can't leak through.
var shelleyEnvKeys = []string{
	"SHELLEY_CONVERSATION_ID",
	"SHELLEY_CONVERSATION_SLUG",
	"SHELLEY_PARENT_CONVERSATION_ID",
	"SHELLEY_MODEL",
	"SHELLEY_USER_EMAIL",
	"SHELLEY_CWD",
	"SHELLEY_GIT_ROOT",
	"SHELLEY_PORT",
	"SHELLEY_URL",
	"SHELLEY_SOCKET",
}

// Environ returns the SHELLEY_* "KEY=VALUE" entries for this context, and
// PATH with BinDir before the server's own. cwd is the working directory the
// command will run in; it is used to derive SHELLEY_CWD and SHELLEY_GIT_ROOT. Empty values are omitted so hooks can use ordinary
// "is it set?" tests.
func (e ShelleyEnv) Environ(cwd string) []string {
	var out []string
	add := func(k, v string) {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	add("SHELLEY_CONVERSATION_ID", e.ConversationID)
	add("SHELLEY_CONVERSATION_SLUG", e.ConversationSlug)
	add("SHELLEY_PARENT_CONVERSATION_ID", e.ParentConversationID)
	add("SHELLEY_MODEL", e.Model)
	add("SHELLEY_USER_EMAIL", e.UserEmail)
	add("SHELLEY_CWD", cwd)
	if cwd != "" {
		if st := gitstate.GetGitState(cwd); st != nil && st.IsRepo && st.Worktree != "" {
			add("SHELLEY_GIT_ROOT", st.Worktree)
		}
	}
	if e.Port > 0 {
		add("SHELLEY_PORT", fmt.Sprintf("%d", e.Port))
		add("SHELLEY_URL", fmt.Sprintf("http://localhost:%d", e.Port))
	}
	add("SHELLEY_SOCKET", e.Socket)
	// Later entries win in os/exec, and login shells keep what PATH holds
	// when they add their own directories. Without a PATH of the server's,
	// the shell's default stays: an empty entry would be the current directory.
	if path := os.Getenv("PATH"); e.BinDir != "" && path != "" {
		out = append(out, "PATH="+e.BinDir+string(os.PathListSeparator)+path)
	}
	return out
}

// stripShelleyEnv returns env with any ShelleyEnv-managed entries removed. It
// mutates and returns env (like slices.DeleteFunc); pass a copy if the original
// must be preserved.
func stripShelleyEnv(env []string) []string {
	return slices.DeleteFunc(env, func(s string) bool {
		for _, k := range shelleyEnvKeys {
			if strings.HasPrefix(s, k+"=") {
				return true
			}
		}
		return false
	})
}
