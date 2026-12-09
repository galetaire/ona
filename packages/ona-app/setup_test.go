package onaapp

import (
	"os"
	"testing"

	"github.com/galetaire/ona/packages/ona-relay/ona"
)

// Tests never ask real relays for profiles.
func TestMain(m *testing.M) {
	ona.ProfileRelays = nil
	os.Exit(m.Run())
}
