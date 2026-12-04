package claudetool

import (
	"fmt"
	"slices"
	"strings"
)

// readOnlyArgv runs argv under sandbox-exec with a profile that denies
// writes outside readOnlyWritable, and to wd even when it lies inside one,
// and connections to the Shelley server's sockets and port.
func readOnlyArgv(argv []string, wd string, env ShelleyEnv) ([]string, error) {
	return append([]string{"/usr/bin/sandbox-exec", "-p", darwinReadOnlyProfile(readOnlyWritable(), realPath(wd), env)}, argv...), nil
}

func darwinReadOnlyProfile(writable []string, wd string, env ShelleyEnv) string {
	var p strings.Builder
	p.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n")
	for _, d := range writable {
		fmt.Fprintf(&p, "(allow file-write* (subpath %s))\n", sbplQuote(d))
	}
	// The last matching rule wins, so this keeps a working directory under
	// /tmp read-only too.
	if slices.ContainsFunc(writable, func(d string) bool { return within(wd, d) }) {
		fmt.Fprintf(&p, "(deny file-write* (subpath %s))\n", sbplQuote(wd))
	}
	for _, s := range shelleySockets(env) {
		fmt.Fprintf(&p, "(deny network-outbound (remote unix-socket (path-literal %s)))\n", sbplQuote(s))
	}
	if env.Port > 0 {
		fmt.Fprintf(&p, "(deny network-outbound (remote ip \"*:%d\"))\n", env.Port)
	}
	return p.String()
}

// ReadOnlyHelperMain is the Linux sandbox's re-exec entry point; macOS
// needs none.
func ReadOnlyHelperMain() {}

// sbplQuote quotes s as a profile string literal.
func sbplQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
