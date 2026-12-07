//go:build !darwin && !linux

package claudetool

import (
	"fmt"
	"runtime"
)

func readOnlyArgv(argv []string, wd, exitPath, privateTmp string, env ShelleyEnv) ([]string, error) {
	return nil, fmt.Errorf("read-only bash has no write sandbox on %s", runtime.GOOS)
}

// ReadOnlyHelperMain is the Linux sandbox's re-exec entry point.
func ReadOnlyHelperMain() {}
