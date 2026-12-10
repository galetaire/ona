package ona

import (
	"os"
	"testing"
	"time"
)

// Tests never ask real relays for profiles; TestNaming starts its own.
func TestMain(m *testing.M) {
	ProfileRelays = nil
	// Nor wait as long for a lookup (savednames.go)
	quickWait = 300 * time.Millisecond
	askAgain = []time.Duration{10 * time.Millisecond}
	recheckAfter = []time.Duration{100 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond}
	os.Exit(m.Run())
}
