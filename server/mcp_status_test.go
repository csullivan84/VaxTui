package server

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"

	"shelley.exe.dev/mcp/mcptest"
)

// nextMCPStatus returns the next MCP status frame, skipping other frames.
func nextMCPStatus(t *testing.T, next func() (StreamResponse, bool)) McpServerStatusEvent {
	t.Helper()
	for {
		frame, ok := next()
		if !ok {
			t.Fatal("stream ended")
		}
		if frame.McpServerStatus != nil {
			return *frame.McpServerStatus
		}
	}
}

func (e *mcpEnv) wantStatus(name, status, messagePart string) {
	e.t.Helper()
	var servers []mcpServerJSON
	if err := json.Unmarshal([]byte(e.want(200, "GET", "/api/mcp/servers", "", "")), &servers); err != nil {
		e.t.Fatal(err)
	}
	for _, s := range servers {
		if s.Name != name {
			continue
		}
		if s.Status != status || !strings.Contains(s.StatusMessage, messagePart) {
			e.t.Fatalf("%s: status %q %q, want %q with %q", name, s.Status, s.StatusMessage, status, messagePart)
		}
		return
	}
	e.t.Fatalf("no server %q", name)
}

// A server that cannot be reached says so with the error; reaching it later
// says connected; only changes are broadcast.
func TestMCPServerStatusFollowsConnections(t *testing.T) {
	e := newMCPEnv(t, "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + ln.Addr().String() + "/mcp"
	ln.Close()
	e.add("t", dead)
	e.wantStatus("t", "", "")
	next, _ := e.srv.streamPub.SubscribeWithStatus(t.Context(), -1)

	e.do("POST", "/api/mcp/servers/t/call", "c1", `{"tool":"echo","arguments":{}}`)
	got := nextMCPStatus(t, next)
	if got.Server != "t" || got.Status != "failed" || got.Previous != "" || !strings.Contains(got.Message, "connect") {
		t.Fatalf("first failure: %+v", got)
	}
	e.wantStatus("t", "failed", "connect")
	// The same failure again is not a change.
	e.do("POST", "/api/mcp/servers/t/call", "c2", `{"tool":"echo","arguments":{}}`)

	f := mcptest.NewServer(t)
	e.want(200, "PUT", "/api/mcp/servers/t", "", fmt.Sprintf(`{"url":%q}`, f.URL))
	if got := e.call("t", "c1", "echo", `{"text":"hi"}`); got != "hi" {
		t.Fatalf("call: %q", got)
	}
	got = nextMCPStatus(t, next)
	if got.Status != "connected" || got.Previous != "failed" {
		t.Fatalf("after the failure: %+v", got)
	}
	e.wantStatus("t", "connected", "")
	// Another scope's routine connect changes nothing, so nothing is sent:
	// the next frame is the logout below's, not a second "connected".
	e.call("t", "c2", "echo", `{"text":"again"}`)
	e.srv.mcp.CloseServer("t")
	e.call("t", "c1", "echo", `{"text":"after idle"}`)
	e.want(200, "PUT", "/api/mcp/servers/t", "", fmt.Sprintf(`{"url":%q}`, dead))
	e.do("POST", "/api/mcp/servers/t/call", "c1", `{"tool":"echo","arguments":{}}`)
	if got := nextMCPStatus(t, next); got.Status != "failed" || got.Previous != "connected" {
		t.Fatalf("routine connects were broadcast: %+v", got)
	}
}

// Sign-in states: needed, signing in, signed in, signed out.
func TestMCPServerStatusFollowsSignIn(t *testing.T) {
	e, _ := newOAuthEnv(t)
	next, _ := e.srv.streamPub.SubscribeWithStatus(t.Context(), -1)
	e.wantLoginRequired()
	if got := nextMCPStatus(t, next); got.Status != "sign_in_required" {
		t.Fatalf("401: %+v", got)
	}
	e.wantStatus("linear", "sign_in_required", "")
	e.login()
	if got := nextMCPStatus(t, next); got.Status != "signing_in" {
		t.Fatalf("login started: %+v", got)
	}
	if got := nextMCPStatus(t, next); got.Status != "signed_in" || got.Previous != "signing_in" {
		t.Fatalf("login completed: %+v", got)
	}
	e.wantStatus("linear", "signed_in", "")
	e.want(204, "POST", "/api/mcp/servers/linear/logout", "", "")
	if got := nextMCPStatus(t, next); got.Status != "signed_out" {
		t.Fatalf("logout: %+v", got)
	}
}

// A failed sign-in's message is the cause alone: the UI names the server.
func TestMCPServerStatusSignInFailureNamesTheCauseOnce(t *testing.T) {
	e, as := newOAuthEnv(t)
	as.RefuseRegistration()
	e.browse("/mcp/login/linear")
	e.wantStatus("linear", "sign_in_failed", "refused to register")
	if s := e.srv.mcp.Status("linear"); strings.Contains(s.Message, "logging in to") {
		t.Fatalf("message repeats the server: %q", s.Message)
	}
}

// Logging out while a sign-in waits on the browser cancels it quietly: it is
// not a failed sign-in.
func TestMCPServerStatusCancelledSignInIsNotAFailure(t *testing.T) {
	e, _ := newOAuthEnv(t)
	next, _ := e.srv.streamPub.SubscribeWithStatus(t.Context(), -1)
	if loc := e.navigate(e.ts.URL + "/mcp/login/linear").Header.Get("Location"); loc == "" {
		t.Fatal("login link gave no authorization URL")
	}
	if got := nextMCPStatus(t, next); got.Status != "signing_in" {
		t.Fatalf("login started: %+v", got)
	}
	e.want(204, "POST", "/api/mcp/servers/linear/logout", "", "")
	if got := nextMCPStatus(t, next); got.Status != "" || got.Previous != "signing_in" {
		t.Fatalf("cancelled sign-in: %+v", got)
	}
	e.wantStatus("linear", "", "")
}

// Deleting a server forgets its status; moving it to another origin forgets
// its sign-in status.
func TestMCPServerStatusIsForgottenWithTheServer(t *testing.T) {
	e := newMCPEnv(t, "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + ln.Addr().String() + "/mcp"
	ln.Close()
	e.add("t", dead)
	e.do("POST", "/api/mcp/servers/t/call", "c1", `{"tool":"echo","arguments":{}}`)
	e.wantStatus("t", "failed", "connect")
	e.want(204, "DELETE", "/api/mcp/servers/t", "", "")
	e.add("t", dead)
	e.wantStatus("t", "", "")

	o, _ := newOAuthEnv(t)
	o.wantLoginRequired()
	o.wantStatus("linear", "sign_in_required", "")
	o.want(200, "PUT", "/api/mcp/servers/linear", "", fmt.Sprintf(`{"url":%q}`, mcptest.NewServer(t).URL))
	o.wantStatus("linear", "", "")
}
