package claudetool

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"shelley.exe.dev/claudetool/browse"
)

// Shelley's own temp files: background job logs and exit files in
// shelley-jobs (see bashJobDir), large-output dumps in shelley-output-*,
// read_code overflow dirs in shelley-read-code-results-*, read-only sandbox
// dirs in shelley-readonly-*, revealed secret files in shelley-secret-*, and
// browser tool files in /tmp/shelley-{screenshots,console-logs,downloads}.
// A finished job's files, output dumps, and browser files go after
// finishedJobMaxAge; revealed secret files go after secretFileMaxAge (matching
// server secretLifetime); a log with no exit file may belong to a quiet job
// that is still running, so it goes only after orphanLogMaxAge.
const (
	finishedJobMaxAge = 7 * 24 * time.Hour
	orphanLogMaxAge   = 30 * 24 * time.Hour
	secretFileMaxAge  = 24 * time.Hour
)

// PruneStaleTempFiles removes Shelley's stale temp files from os.TempDir()
// and browser temp directories, returning how many entries it removed. Run
// once at startup.
func PruneStaleTempFiles(now time.Time) int {
	return pruneStaleTempFilesIn(os.TempDir(), []string{
		browse.ScreenshotDir,
		browse.ConsoleLogsDir,
		browse.DownloadDir,
	}, now)
}

func pruneStaleTempFiles(tempDir string, now time.Time) int {
	return pruneStaleTempFilesIn(tempDir, []string{
		filepath.Join(tempDir, filepath.Base(browse.ScreenshotDir)),
		filepath.Join(tempDir, filepath.Base(browse.ConsoleLogsDir)),
		filepath.Join(tempDir, filepath.Base(browse.DownloadDir)),
	}, now)
}

func pruneStaleTempFilesIn(tempDir string, browseDirs []string, now time.Time) int {
	removed := 0
	older := func(info os.FileInfo, age time.Duration) bool {
		return now.Sub(info.ModTime()) > age
	}

	jobs := filepath.Join(tempDir, "shelley-jobs")
	if entries, err := os.ReadDir(jobs); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				continue
			}
			if id, ok := strings.CutSuffix(name, ".exit"); ok {
				// An exit file whose log is already gone.
				exitPath := filepath.Join(jobs, name)
				if _, err := os.Stat(filepath.Join(jobs, id+".log")); os.IsNotExist(err) {
					if info, err := os.Stat(exitPath); err == nil && older(info, finishedJobMaxAge) && os.Remove(exitPath) == nil {
						removed++
					}
				}
				continue
			}
			if !strings.HasSuffix(name, ".log") {
				continue
			}
			id := strings.TrimSuffix(name, ".log")
			logPath := filepath.Join(jobs, name)
			exitPath := filepath.Join(jobs, id+".exit")
			logInfo, err := os.Stat(logPath)
			if err != nil {
				continue
			}
			if exitInfo, err := os.Stat(exitPath); err == nil {
				if older(exitInfo, finishedJobMaxAge) && older(logInfo, finishedJobMaxAge) {
					if os.Remove(logPath) == nil {
						removed++
					}
					if os.Remove(exitPath) == nil {
						removed++
					}
				}
				continue
			}
			if older(logInfo, orphanLogMaxAge) && os.Remove(logPath) == nil {
				removed++
			}
		}
	}

	if entries, err := os.ReadDir(tempDir); err == nil {
		for _, e := range entries {
			name := e.Name()
			switch {
			case e.IsDir() && (strings.HasPrefix(name, "shelley-output-") ||
				strings.HasPrefix(name, "shelley-read-code-results-") ||
				strings.HasPrefix(name, "shelley-readonly-")):
				info, err := e.Info()
				if err != nil || !older(info, finishedJobMaxAge) {
					continue
				}
				if os.RemoveAll(filepath.Join(tempDir, name)) == nil {
					removed++
				}
			case !e.IsDir() && strings.HasPrefix(name, "shelley-secret-"):
				info, err := e.Info()
				if err != nil || !older(info, secretFileMaxAge) {
					continue
				}
				if os.Remove(filepath.Join(tempDir, name)) == nil {
					removed++
				}
			}
		}
	}

	for _, dir := range browseDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil || !older(info, finishedJobMaxAge) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			var rmErr error
			if e.IsDir() {
				rmErr = os.RemoveAll(path)
			} else {
				rmErr = os.Remove(path)
			}
			if rmErr == nil {
				removed++
			}
		}
	}
	return removed
}
