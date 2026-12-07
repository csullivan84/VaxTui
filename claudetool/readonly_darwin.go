package claudetool

import (
	"fmt"
	"path/filepath"
	"strings"
)

// readOnlyArgv runs argv under sandbox-exec with a profile that denies
// writes outside readOnlyWritable, and to the tree around wd even when it
// lies inside one; writes to other jobs' files; signals to processes
// outside the sandbox; and connections to the Shelley server's sockets and
// port. exitPath is the job's own exit file, which its wrapper writes.
func readOnlyArgv(argv []string, wd, exitPath, privateTmp string, env ShelleyEnv) ([]string, error) {
	return append([]string{"/usr/bin/sandbox-exec", "-p", darwinReadOnlyProfile(readOnlyWritable(privateTmp), realPath(wd), exitPath, env)}, argv...), nil
}

func darwinReadOnlyProfile(writable []string, wd, exitPath string, env ShelleyEnv) string {
	var p strings.Builder
	p.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n")
	for _, d := range writable {
		fmt.Fprintf(&p, "(allow file-write* (subpath %s))\n", sbplQuote(d))
	}
	// The last matching rule wins: only this job's own exit file is
	// writable among the jobs' files.
	fmt.Fprintf(&p, "(deny file-write* (subpath %s))\n", sbplQuote(realPath(bashJobDir())))
	exitPath = filepath.Join(realPath(filepath.Dir(exitPath)), filepath.Base(exitPath))
	fmt.Fprintf(&p, "(allow file-write* (literal %s) (literal %s))\n", sbplQuote(exitPath), sbplQuote(exitPath+".tmp"))
	// A working directory under /tmp stays read-only too, with the tree it
	// lies in there (its repository): the writable directory's entry on
	// the way to it.
	if tree := treeInWritable(writable, wd); tree != "" {
		fmt.Fprintf(&p, "(deny file-write* (subpath %s))\n", sbplQuote(tree))
	}
	p.WriteString("(deny signal)\n(allow signal (target same-sandbox))\n")
	for _, s := range shelleySockets(env) {
		fmt.Fprintf(&p, "(deny network-outbound (remote unix-socket (path-literal %s)))\n", sbplQuote(s))
	}
	if env.Port > 0 {
		fmt.Fprintf(&p, "(deny network-outbound (remote ip \"*:%d\"))\n", env.Port)
	}
	return p.String()
}

// treeInWritable returns the entry, of the innermost writable directory
// holding wd, that wd lies in (wd's top directory there), or "" if no
// writable directory holds wd. It returns wd itself when wd is that
// writable directory, or when the entry holds another writable directory
// (wd under /private/var/folders beside $TMPDIR), which must stay writable.
func treeInWritable(writable []string, wd string) string {
	inner := ""
	for _, d := range writable {
		if within(wd, d) && len(d) > len(inner) {
			inner = d
		}
	}
	if inner == "" {
		return ""
	}
	rel, err := filepath.Rel(inner, wd)
	if err != nil || rel == "." {
		return wd
	}
	top, _, _ := strings.Cut(rel, string(filepath.Separator))
	tree := filepath.Join(inner, top)
	for _, d := range writable {
		if within(d, tree) {
			return wd
		}
	}
	return tree
}

// ReadOnlyHelperMain is the Linux sandbox's re-exec entry point; macOS
// needs none.
func ReadOnlyHelperMain() {}

// sbplQuote quotes s as a profile string literal.
func sbplQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
