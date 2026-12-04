package claudetool

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"syscall"

	"github.com/landlock-lsm/go-landlock/landlock"
)

// readOnlyHelperArg is the hidden subcommand that restricts itself with
// Landlock and then execs a command: Go cannot run code between fork and
// exec, so the sandbox needs a process of its own. ReadOnlyHelperMain runs
// it; every binary that runs a read-only BashTool (shelley, and the test
// binaries of the packages that do) calls ReadOnlyHelperMain first.
const readOnlyHelperArg = "readonly-exec"

// readOnlyArgv runs argv through this binary's helper, which lets it
// write only readOnlyWritable. Landlock grants by path and cannot deny a
// directory inside a granted one, so a working directory inside one is
// refused. Landlock does not stop connections to the Shelley server.
func readOnlyArgv(argv []string, wd, exitPath string, env ShelleyEnv) ([]string, error) {
	writable := readOnlyWritable()
	wd = realPath(wd)
	if i := slices.IndexFunc(writable, func(d string) bool { return within(wd, d) }); i >= 0 {
		return nil, fmt.Errorf("read-only bash cannot keep %s read-only: it is inside %s, which commands may write", wd, writable[i])
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{self, readOnlyHelperArg}
	args = append(args, writable...)
	args = append(args, "--")
	return append(args, argv...), nil
}

// ReadOnlyHelperMain runs the read-only helper when this process was
// started as one (os.Args: binary, readOnlyHelperArg, writable dirs, "--",
// command), and returns otherwise.
func ReadOnlyHelperMain() {
	if len(os.Args) < 2 || os.Args[1] != readOnlyHelperArg {
		return
	}
	args := os.Args[2:]
	sep := slices.Index(args, "--")
	if sep < 0 || sep == len(args)-1 {
		fmt.Fprintln(os.Stderr, "usage: shelley readonly-exec <writable dir>... -- <command>")
		os.Exit(2)
	}
	writable, argv := args[:sep], args[sep+1:]
	// V3 is the first ABI that handles every kind of write (truncate came
	// last); without it the restriction fails instead of doing less.
	err := landlock.V3.RestrictPaths(
		landlock.RODirs("/"),
		landlock.RWDirs(writable...).WithRefer().IgnoreIfMissing(),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read-only bash needs Landlock (Linux 6.2 or later): %v\n", err)
		os.Exit(126)
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(127)
	}
	err = syscall.Exec(path, argv, os.Environ())
	fmt.Fprintln(os.Stderr, err)
	os.Exit(126)
}
