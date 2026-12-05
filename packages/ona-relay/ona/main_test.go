package ona

import (
	"os"
	"testing"
)

// Tests never ask real relays for profiles; TestNaming starts its own.
func TestMain(m *testing.M) {
	ProfileRelays = nil
	os.Exit(m.Run())
}
