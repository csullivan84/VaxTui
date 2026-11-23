package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const gitDiffMaxBytes = 2 << 20

type gitDiffSide struct {
	exists bool
	size   int64
	object string
	path   string
}

// gitIn runs git in root.
func gitIn(root string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	return cmd
}

// withStderr adds a failed command's stderr to its error.
func withStderr(err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return err
}

func gitDiffBlob(root, ref, path string) (gitDiffSide, error) {
	out, err := gitIn(root, "ls-tree", "-l", "-z", ref, "--", ":(literal)"+path).Output()
	if err != nil {
		return gitDiffSide{}, withStderr(err)
	}
	if len(out) == 0 {
		return gitDiffSide{}, nil
	}
	metadata, _, ok := strings.Cut(string(out), "\t")
	fields := strings.Fields(metadata)
	if !ok || len(fields) != 4 {
		return gitDiffSide{}, fmt.Errorf("invalid tree entry for %s", path)
	}
	if fields[1] != "blob" {
		return gitDiffSide{}, nil
	}
	size, err := strconv.ParseInt(fields[3], 10, 64)
	if err != nil {
		return gitDiffSide{}, err
	}
	return gitDiffSide{exists: true, size: size, object: fields[2]}, nil
}

func gitDiffWorkingFile(root, path string) (gitDiffSide, error) {
	fullPath := filepath.Join(root, path)
	fi, err := os.Stat(fullPath)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return gitDiffSide{}, nil
	}
	if err != nil {
		return gitDiffSide{}, err
	}
	if fi.IsDir() {
		return gitDiffSide{}, nil
	}
	return gitDiffSide{exists: true, size: fi.Size(), path: fullPath}, nil
}

// A negative limit is for explicit downloads; preview reads are always bounded.
func readGitDiffSide(root string, side gitDiffSide, limit int64) ([]byte, error) {
	if !side.exists {
		return nil, nil
	}
	if side.path != "" {
		f, err := os.Open(side.path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if limit < 0 {
			return io.ReadAll(f)
		}
		return io.ReadAll(io.LimitReader(f, limit))
	}
	cmd := gitIn(root, "cat-file", "blob", side.object)
	if limit < 0 {
		return cmd.Output()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out, readErr := io.ReadAll(io.LimitReader(stdout, limit))
	truncated := int64(len(out)) == limit
	if truncated || readErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil && !truncated {
		return nil, fmt.Errorf("read file: %w: %s", waitErr, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func gitDiffLimitReason(old, new []byte) string {
	if len(old)+len(new) > gitDiffMaxBytes {
		return "Combined file size exceeds 2 MiB."
	}
	for _, data := range [][]byte{old, new} {
		lines, lineBytes := 1, 0
		for _, b := range data {
			if b == '\n' {
				lines++
				lineBytes = 0
			} else {
				lineBytes++
			}
			if lines > 20000 {
				return "A file exceeds 20,000 lines."
			}
			if lineBytes > 20000 {
				return "A line exceeds 20,000 bytes."
			}
		}
	}
	return ""
}

func serveGitPatch(w http.ResponseWriter, r *http.Request, root string, revs []string, path, oldPath string, oldSide, newSide gitDiffSide) {
	options := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-relative", "--src-prefix=a/", "--dst-prefix=b/", "--binary"}
	args := append([]string{}, options...)
	args = append(args, revs...)
	args = append(args, "--", ":(literal)"+path, ":(exclude,literal)"+path+"/")
	if oldPath != path {
		args = append(args, ":(literal)"+oldPath, ":(exclude,literal)"+oldPath+"/")
	}
	noIndex := false
	if len(revs) == 1 && !oldSide.exists && newSide.exists {
		tracked, err := gitIn(root, "ls-files", "-z", "--", ":(literal)"+path, ":(exclude,literal)"+path+"/").Output()
		if err != nil {
			http.Error(w, withStderr(err).Error(), http.StatusInternalServerError)
			return
		}
		if len(tracked) == 0 {
			noIndex = true
			args = append([]string{}, options...)
			workingPath := path
			if workingPath == "-" {
				workingPath = "./-"
				// Let git apply strip ./ rather than leave it in the filename.
				args = append(args, "--no-prefix")
			}
			args = append(args, "--no-index", "--", os.DevNull, workingPath)
		}
	}
	// Spool before sending headers so a failed git command is an HTTP error,
	// not a successful download containing a truncated patch.
	f, err := os.CreateTemp("", "shelley-diff-*.patch")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	cmd := gitIn(root, args...)
	cmd.Stdout = f
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	if noIndex && errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		err = nil // --no-index uses 1 for a successful diff with changes.
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("generate patch: %v: %s", err, strings.TrimSpace(stderr.String())), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/x-patch")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(path) + ".patch"}))
	http.ServeContent(w, r, filepath.Base(path)+".patch", time.Time{}, f)
}
