package ona

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// What a refresh says it's doing, for the phone's first look.
func TestRefreshStage(t *testing.T) {
	ctx := context.Background()
	me := newKey()
	here, other := startOna(t, 0, me.pk), startOna(t, 0, me.pk)
	records := mapLookup(map[string][]string{"_nostr.mine": {"v=nostr1;pk=" + me.pk + ";inbox=" + here.url + "," + other.url}})
	gate := make(chan struct{})
	var holding atomic.Bool
	lookup := func(ctx context.Context, owner string) (TXTAnswer, error) {
		if holding.Load() {
			<-gate
		}
		return records(ctx, owner)
	}
	in, err := NewInbox(t.TempDir(), lookup, here.home(), here.url)
	if err != nil {
		t.Fatal(err)
	}
	in.UseSigner(signerFor(t, me))
	if _, err := in.SetAddress(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	var synced atomic.Bool
	in.HandshakeSynced = synced.Load

	// Its record isn't saved yet, as on a new device
	in.mu.Lock()
	in.saved = map[string]savedName{}
	in.mu.Unlock()
	holding.Store(true)
	done := in.StartRefresh(true)
	waitStage := func(want string) {
		t.Helper()
		for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(10 * time.Millisecond) {
			if in.Status().Stage == want {
				return
			}
		}
		t.Fatalf("the stage is %q, not %q", in.Status().Stage, want)
	}
	waitStage("handshake") // checking the address, but Handshake isn't synced yet
	synced.Store(true)
	waitStage("address")
	holding.Store(false)
	close(gate)
	<-done
	s := in.Status()
	if s.Stage != "" || s.Refreshing || s.Relays != [2]int{1, 1} {
		t.Fatalf("after the refresh: stage %q, relays %v", s.Stage, s.Relays)
	}
}
