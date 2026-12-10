package ona

// The records of the names Ona has checked, kept on this device
// (names.json): opening Ona, or writing to someone, doesn't wait for the
// Handshake network each time, nor fail while it can't be reached. A saved
// record was proven like any other (Resolve); it's looked up again whenever
// it's used, and goes when the new answer is another.
//
// How far a saved record counts:
//   - yours, to read your inbox relays: until a lookup says otherwise
//   - someone's, to write to them: a day (savedFor), as a sender's name
//     does (namingRetry), and only when a new lookup doesn't answer quickly
//
// A lookup that fails proves nothing (transientLookup): what's saved stays.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	savedFor  = 24 * time.Hour
	lookupFor = 20 * time.Second
	// A saved record that isn't looked up again for this long is dropped
	dropSavedAfter = 60 * 24 * time.Hour
)

// Shorter in tests
var (
	// How long sending waits for a new lookup when it can do without
	quickWait = 3 * time.Second
	// The pauses before a lookup that failed is tried again, while you wait
	askAgain = []time.Duration{time.Second, 3 * time.Second}
	// And for your own name, in the background
	recheckAfter = []time.Duration{3 * time.Second, 10 * time.Second, 30 * time.Second, time.Minute}
)

type savedName struct {
	Resolution
	At int64 `json:"at"` // when it was proven
}

func (in *Inbox) savedPath() string { return filepath.Join(in.dataDir, "names.json") }

// loadSaved reads names.json once. Callers hold mu.
func (in *Inbox) loadSaved() {
	if in.saved != nil {
		return
	}
	in.saved = map[string]savedName{}
	if data, err := os.ReadFile(in.savedPath()); err == nil {
		json.Unmarshal(data, &in.saved)
	}
}

// resolve is Resolve, keeping what it proves.
func (in *Inbox) resolve(ctx context.Context, address string) Resolution {
	res := Resolve(ctx, in.lookup, address)
	a, err := ParseAddress(address)
	if err != nil {
		return res
	}
	if transientLookup(res.Code) {
		log.Printf("Looking up %s: %s", a.Address, res.Reason)
		return res
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.loadSaved()
	old, had := in.saved[a.Address]
	now := time.Now()
	if res.OK {
		in.saved[a.Address] = savedName{res, now.Unix()}
		// The same as a moment ago: not worth a write
		if had && now.Sub(time.Unix(old.At, 0)) < 10*time.Minute && sameRecord(old.Resolution, res) {
			in.saved[a.Address] = old
			return res
		}
	} else if !had {
		return res
	} else {
		delete(in.saved, a.Address)
	}
	for k, s := range in.saved {
		if now.Sub(time.Unix(s.At, 0)) > dropSavedAfter {
			delete(in.saved, k)
		}
	}
	if err := writeJSONFile(in.savedPath(), in.saved); err != nil {
		log.Printf("Saving the names looked up: %v", err)
	}
	return res
}

func sameRecord(a, b Resolution) bool {
	return a.PubKey == b.PubKey && a.Owner == b.Owner && a.Picture == b.Picture &&
		slices.Equal(a.Inbox, b.Inbox) && slices.Equal(a.Relays, b.Relays)
}

// savedRecord: address's saved record, if it's no older than within (0 = any)
func (in *Inbox) savedRecord(address string, within time.Duration) (Resolution, bool) {
	a, err := ParseAddress(address)
	if err != nil {
		return Resolution{}, false
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.loadSaved()
	s, ok := in.saved[a.Address]
	if !ok || !s.OK || (within > 0 && time.Since(time.Unix(s.At, 0)) > within) {
		return Resolution{}, false
	}
	return s.Resolution, true
}

// resolveWithin looks address up for at most wait; ok is false when that
// didn't settle it. The lookup goes on meanwhile, for what's saved.
func (in *Inbox) resolveWithin(ctx context.Context, address string, wait time.Duration) (res Resolution, ok bool) {
	found := make(chan Resolution, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupFor)
		defer cancel()
		found <- in.resolve(ctx, address)
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case res := <-found:
		return res, !transientLookup(res.Code)
	case <-timer.C:
	case <-ctx.Done():
	}
	return Resolution{}, false
}

// resolveToWrite: someone's record, to write to them: looked up now, or
// their saved one if that isn't quick.
func (in *Inbox) resolveToWrite(ctx context.Context, address string) Resolution {
	if saved, ok := in.savedRecord(address, savedFor); ok {
		if res, ok := in.resolveWithin(ctx, address, quickWait); ok {
			return res
		}
		return saved
	}
	return in.resolvePatiently(ctx, address)
}

// resolvePatiently is resolve for an answer someone waits for: asked again
// when the network doesn't answer, as when it's only coming up.
func (in *Inbox) resolvePatiently(ctx context.Context, address string) Resolution {
	ctx, cancel := context.WithTimeout(ctx, lookupFor)
	defer cancel()
	for _, pause := range askAgain {
		res := in.resolve(ctx, address)
		if res.Code != "unreachable" || ctx.Err() != nil {
			return res
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return res
		}
	}
	return in.resolve(ctx, address)
}

// lookupProblem: why a lookup didn't give a key, as people read it. When the
// network couldn't be asked, the details are in the log and the address
// check.
func lookupProblem(address string, res Resolution) string {
	if res.Code == "unreachable" {
		return fmt.Sprintf("Ona couldn't check %s on the Handshake network just now. Check your connection.", address)
	}
	return res.Reason
}

// ---------- your own name ----------

// ownRecord: your name's record, for a refresh: the saved one, checked
// again in the background, so reading your mail doesn't wait for it.
func (in *Inbox) ownRecord(ctx context.Context, signer Signer, address string) Resolution {
	me := signer.PublicKey()
	saved, ok := in.savedRecord(address, 0)
	if ok = ok && saved.PubKey == me; ok {
		in.mu.Lock()
		if in.signer == signer && in.state.Address == address && in.selfCheck == nil {
			in.selfCheck = &saved
			in.notePicture(me, saved)
		}
		in.mu.Unlock()
		in.recheckOwn(signer, address, saved, true)
		return saved
	}
	ctx, cancel := context.WithTimeout(ctx, lookupFor)
	defer cancel()
	res := in.resolve(ctx, address)
	if transientLookup(res.Code) {
		in.recheckOwn(signer, address, res, false)
	} else {
		in.noteOwn(signer, address, res)
	}
	return res
}

// noteOwn keeps what a lookup of your name settled. It says whether the
// name and the signer are still yours.
func (in *Inbox) noteOwn(signer Signer, address string, res Resolution) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.signer != signer || in.state.Address != address {
		return false
	}
	in.selfCheck = &res
	in.notePicture(signer.PublicKey(), res)
	return true
}

// recheckOwn looks your name up in the background until a lookup settles
// it, and refreshes if your inbox relays aren't those of used. One at a
// time; each refresh begins another.
func (in *Inbox) recheckOwn(signer Signer, address string, used Resolution, now bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.rechecking {
		return
	}
	in.rechecking = true
	pauses := recheckAfter
	if now {
		pauses = append([]time.Duration{0}, pauses...)
	}
	go func() {
		changed := false
		for _, pause := range pauses {
			time.Sleep(pause)
			in.mu.Lock()
			mine := in.signer == signer && in.state.Address == address
			in.mu.Unlock()
			if !mine {
				break
			}
			ctx, cancel := context.WithTimeout(context.Background(), lookupFor)
			res := in.resolve(ctx, address)
			cancel()
			if transientLookup(res.Code) {
				continue
			}
			changed = in.noteOwn(signer, address, res) && res.OK && !slices.Equal(res.Inbox, used.Inbox)
			break
		}
		in.mu.Lock()
		in.rechecking = false
		busy := in.refreshDone
		if !in.refreshing {
			busy = nil
		}
		in.mu.Unlock()
		if changed {
			if busy != nil {
				<-busy // it reads the relays your record gave before
			}
			in.StartRefresh(true)
		}
	}()
}
