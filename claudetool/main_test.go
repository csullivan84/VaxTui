package claudetool

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	ReadOnlyHelperMain() // read-only bash re-runs this binary as its sandbox helper
	os.Exit(m.Run())
}
