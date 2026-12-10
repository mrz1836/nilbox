package terminal

import (
	"os"
	"testing"

	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestMain plays a fake tool when the test binary was started as one, as the run-once
// script tests' fake agent is.
func TestMain(m *testing.M) {
	testutil.FakeToolMain()
	os.Exit(m.Run())
}
