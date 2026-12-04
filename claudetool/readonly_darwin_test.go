package claudetool

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/josharian/sockpath"
)

// On macOS a read-only command cannot reach the Shelley server, by its
// socket or its port, so it cannot drive a conversation that writes.
func TestReadOnlyBashCannotReachShelley(t *testing.T) {
	sock := filepath.Join(sockpath.TempDir(t), "ro.sock")
	unixL, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	tcpL, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "reached") })
	for _, l := range []net.Listener{unixL, tcpL} {
		srv := &http.Server{Handler: ok}
		go srv.Serve(l)
		t.Cleanup(func() { srv.Close() })
	}
	port := tcpL.Addr().(*net.TCPAddr).Port
	command := fmt.Sprintf(`{"command":"curl -s --unix-socket %s http://x/; echo; curl -s http://127.0.0.1:%d/; echo; curl -s http://localhost:%d/; echo"}`, sock, port, port)

	for _, readOnly := range []bool{false, true} {
		b := &BashTool{
			WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)),
			ReadOnly:   readOnly,
			Env:        ShelleyEnv{Socket: sock, Port: port},
		}
		out, err := runReadOnly(t, b, command)
		want := "reached\nreached\nreached\n"
		if readOnly {
			want = "\n\n\n"
		}
		if err != nil || out != want {
			t.Fatalf("read-only %v: curl = %q, %v; want %q", readOnly, out, err, want)
		}
	}
}

// The default socket, which `shelley client` falls back to, is blocked too.
func TestReadOnlyBashCannotReachTheDefaultSocket(t *testing.T) {
	config, err := os.MkdirTemp("/tmp", "ro-config-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(config) })
	t.Setenv("XDG_CONFIG_HOME", config)
	if err := os.Mkdir(filepath.Join(config, "shelley"), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(config, "shelley", "shelley.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "reached") })}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })

	b := &BashTool{WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)), ReadOnly: true}
	out, err := runReadOnly(t, b, `{"command":"curl -s --unix-socket \"$XDG_CONFIG_HOME/shelley/shelley.sock\" http://x/; echo"}`)
	if err != nil || out != "\n" {
		t.Fatalf("curl = %q, %v; want the default socket blocked", out, err)
	}
}
