package claudetool

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readOnlyWorkingDir is a working directory outside every directory a
// read-only command may write (t.TempDir is inside one).
func readOnlyWorkingDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "readonly-wd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func runReadOnly(t *testing.T, b *BashTool, input string) (string, error) {
	t.Helper()
	out := b.Tool().Run(t.Context(), json.RawMessage(input))
	if out.Error != nil {
		return "", out.Error
	}
	return out.LLMContent[0].Text, nil
}

func TestReadOnlyBashWritesOnlyTempAndCache(t *testing.T) {
	wd := readOnlyWorkingDir(t)
	b := &BashTool{WorkingDir: NewMutableWorkingDir(wd), ReadOnly: true}

	if out, err := runReadOnly(t, b, `{"command":"touch x"}`); err == nil {
		t.Fatalf("touch in the working directory succeeded: %q", out)
	}
	if _, err := os.Stat(filepath.Join(wd, "x")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("x exists after a read-only touch: %v", err)
	}
	out, err := runReadOnly(t, b, `{"command":"f=$(mktemp) && echo scratch > \"$f\" && cat \"$f\" && rm \"$f\""}`)
	if err != nil || out != "scratch\n" {
		t.Fatalf("temp write = %q, %v; want it to work", out, err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	out, err = runReadOnly(t, b, `{"command":"f=$(mktemp \"`+cache+`/shelley-readonly-XXXXXX\") && echo cached > \"$f\" && cat \"$f\" && rm \"$f\""}`)
	if err != nil || out != "cached\n" {
		t.Fatalf("cache write = %q, %v; want it to work", out, err)
	}
	out, err = runReadOnly(t, b, `{"command":"echo $GIT_OPTIONAL_LOCKS ${SHELLEY_URL-unset}"}`)
	if err != nil || out != "0 unset\n" {
		t.Fatalf("env = %q, %v; want git's optional locks off and no Shelley URL", out, err)
	}
}

func TestReadOnlyBashRefusesBackground(t *testing.T) {
	b := &BashTool{WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)), ReadOnly: true}
	if strings.Contains(string(b.Tool().InputSchema), "background") || strings.Contains(b.Tool().Description, "background") {
		t.Fatal("the read-only bash tool offers the background")
	}
	if out, err := runReadOnly(t, b, `{"command":"echo started","background":true}`); err == nil {
		t.Fatalf("background run = %q, want it refused", out)
	}
}

// A read-only command never moves to the background, not even with a user
// message waiting.
func TestReadOnlyBashIgnoresUserWaiting(t *testing.T) {
	b := &BashTool{
		WorkingDir:                 NewMutableWorkingDir(readOnlyWorkingDir(t)),
		ReadOnly:                   true,
		BackgroundAfter:            time.Millisecond,
		UserWaitingBackgroundAfter: time.Millisecond,
		UserWaiting:                func() (bool, <-chan struct{}) { return true, nil },
	}
	// The command outlasts both background deadlines.
	out, err := runReadOnly(t, b, `{"command":"sleep 0.2; echo finished"}`)
	if err != nil || out != "finished\n" {
		t.Fatalf("command = %q, %v; want it to finish in the foreground", out, err)
	}
}

// A child a read-only command leaves behind does not outlive the call.
func TestReadOnlyBashKillsLeftoverChildren(t *testing.T) {
	b := &BashTool{WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)), ReadOnly: true}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	fifoDir, err := os.MkdirTemp(cache, "shelley-ro-fifo-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(fifoDir) })
	fifo := filepath.Join(fifoDir, "held")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// The shell opens the FIFO before it forks the child, so the child holds
	// its write end when the call returns.
	if out, err := runReadOnly(t, b, `{"command":"exec 3>`+fifo+`; sleep 1000 & echo left"}`); err != nil || out != "left\n" {
		t.Fatalf("command = %q, %v", out, err)
	}
	if err := syscall.SetNonblock(int(r.Fd()), false); err != nil {
		t.Fatal(err)
	}
	eof := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(r)
		eof <- err
	}()
	select {
	case err := <-eof:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the leftover child still holds the FIFO")
	}
}

// A goal reviewer of a conversation on an SSH host has no sandbox there,
// so its bash refuses rather than running unsandboxed there or checking
// this host's copy of the directory.
func TestReadOnlyBashRefusesAnSSHHost(t *testing.T) {
	wd := readOnlyWorkingDir(t)
	b := &BashTool{WorkingDir: NewMutableWorkingDir(wd), HostDir: NewMutableWorkingDir(wd), VM: localVM{}, ReadOnly: true}
	for _, input := range []string{`{"command":"touch x"}`, `{"command":"touch x","ssh_target":"box"}`, `{"command":"touch x","ssh_target":"localhost"}`} {
		out, err := runReadOnly(t, b, input)
		if err == nil || !strings.Contains(err.Error(), "work is on box") {
			t.Fatalf("%s = %q, %v; want it refused naming the host", input, out, err)
		}
	}
	if _, err := os.Stat(filepath.Join(wd, "x")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("x exists after a refused read-only call: %v", err)
	}
}

func TestReadOnlyBashPrivateTempDirCleanedUp(t *testing.T) {
	b := &BashTool{WorkingDir: NewMutableWorkingDir(readOnlyWorkingDir(t)), ReadOnly: true}
	out, err := runReadOnly(t, b, `{"command":"printf '%s' \"$TMPDIR\" && echo hi > \"$TMPDIR/probe\""}`)
	if err != nil {
		t.Fatalf("read-only command failed: %v", err)
	}
	if !strings.Contains(out, "shelley-readonly-") {
		t.Fatalf("TMPDIR = %q, want private shelley-readonly-* dir", out)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private temp dir %q still exists after command exit: %v", out, err)
	}
}
