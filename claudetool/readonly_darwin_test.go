package claudetool

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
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
	webSock := filepath.Join(sockpath.TempDir(t), "web.sock") // -listen-unix
	webL, err := net.Listen("unix", webSock)
	if err != nil {
		t.Fatal(err)
	}
	tcpL, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "reached") })
	for _, l := range []net.Listener{unixL, webL, tcpL} {
		srv := &http.Server{Handler: ok}
		go srv.Serve(l)
		t.Cleanup(func() { srv.Close() })
	}
	port := tcpL.Addr().(*net.TCPAddr).Port
	command := fmt.Sprintf(`{"command":"curl -s --unix-socket %s http://x/; echo; curl -s --unix-socket %s http://x/; echo; curl -s http://127.0.0.1:%d/; echo; curl -s http://localhost:%d/; echo"}`, sock, webSock, port, port)

	for _, readOnly := range []bool{false, true} {
		b := &BashTool{
			WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)),
			ReadOnly:   readOnly,
			Env:        ShelleyEnv{Socket: sock, WebSocket: webSock, Port: port},
		}
		out, err := runReadOnly(t, b, command)
		want := "reached\nreached\nreached\nreached\n"
		if readOnly {
			want = "\n\n\n\n"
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

// A read-only command can signal its own processes but no other, so it
// cannot stop the worker's dev server or jobs.
func TestReadOnlyBashCannotSignalOthers(t *testing.T) {
	other := exec.Command("sleep", "100")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	b := &BashTool{WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)), ReadOnly: true}
	out, err := runReadOnly(t, b, `{"command":"sleep 100 & kill $! && echo own; kill `+strconv.Itoa(other.Process.Pid)+` 2>/dev/null || echo refused"}`)
	if err != nil || out != "own\nrefused\n" {
		t.Fatalf("kill = %q, %v; want its own child killed and the other refused", out, err)
	}
	if err := other.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("the other process is gone: %v", err)
	}
}

// A read-only command cannot change other jobs' logs and exit files.
func TestReadOnlyBashCannotTouchOtherJobs(t *testing.T) {
	if err := os.MkdirAll(bashJobDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(bashJobDir(), "other-*.exit")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	t.Cleanup(func() { os.Remove(f.Name()) })
	b := &BashTool{WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)), ReadOnly: true}
	out, err := runReadOnly(t, b, `{"command":"rm -f `+f.Name()+` 2>/dev/null; echo 9 2>/dev/null >`+f.Name()+`; echo done"}`)
	if err != nil || out != "done\n" {
		t.Fatalf("command = %q, %v", out, err)
	}
	if data, err := os.ReadFile(f.Name()); err != nil || len(data) != 0 {
		t.Fatalf("other job's exit file = %q, %v; want it untouched", data, err)
	}
}

// When the working directory lies inside a temp directory, the directory
// around it there (the repository) is kept read-only too.
func TestReadOnlyBashKeepsTheTreeAroundATempWorkingDir(t *testing.T) {
	repo, err := os.MkdirTemp("/tmp", "ro-repo-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	wd := filepath.Join(repo, "server")
	if err := os.Mkdir(wd, 0o700); err != nil {
		t.Fatal(err)
	}
	b := &BashTool{WorkingDir: NewMutableWorkingDir(wd), ReadOnly: true}
	out, err := runReadOnly(t, b, `{"command":"touch ../outside 2>/dev/null || echo refused; f=$(mktemp) && rm \"$f\" && echo temp"}`)
	if err != nil || out != "refused\ntemp\n" {
		t.Fatalf("command = %q, %v; want the parent refused and temp writable", out, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "outside")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside exists after a read-only touch: %v", err)
	}
}

// A working directory beside the temp directory in a writable folder keeps
// only itself read-only, so temp stays writable.
func TestReadOnlyTreeLeavesOtherWritableDirs(t *testing.T) {
	writable := []string{"/private/var/folders", "/private/var/folders/ab/cd/T", "/tmp"}
	for wd, want := range map[string]string{
		"/tmp/wt/server":                     "/tmp/wt",
		"/tmp":                               "/tmp",
		"/private/var/folders/ab/cd/T/wt/ui": "/private/var/folders/ab/cd/T/wt",
		"/private/var/folders/ab/cd/C/repo":  "/private/var/folders/ab/cd/C/repo",
		"/Users/me/repo":                     "",
	} {
		if got := treeInWritable(writable, wd); got != want {
			t.Errorf("treeInWritable(%s) = %q, want %q", wd, got, want)
		}
	}
}
