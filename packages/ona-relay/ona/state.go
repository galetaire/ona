package ona

// Your inbox's state, shared by your devices: your address, the names you
// know, the senders you accepted or blocked, and each message's marks. It's
// kept as NIP-78 app data (kind 30078) on your relay, NIP-44 encrypted to
// yourself through the signer, so the Umbrel and your phone agree.
//
// The state is a set of entries ("m:<id>" is a message's marks, "c:<key>"
// a contact, "alias:<key>" your alias for someone (aliases.go), "a:" accepted,
// "b:" blocked, "f:" forgotten, "folder:" and
// "box:" your folders in Archive, "bcc:" who you Bcc'd on a message,
// "address" your address), each with
// the time it last changed. Merging takes, entry by entry, the newer change,
// deletions included; so two devices that change different things at once
// both keep their changes.
//
// A signer may be a bunker, whose requests are NIP-44 encrypted too: an
// event it signs must stay well under NIP-44's 64 KiB. So the entries are
// split by the first hex digits of their key's sha256 into shards of at most
// 24 KiB each: one event (d = ona/state) for a small inbox, 16 (ona/state/0
// to f) or 256 for larger ones. A device that needs more shards blanks the
// old ones; readers merge every shard they find.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nbd-wtf/go-nostr"
)

const (
	kindAppData = KindAppData
	stateD      = "ona/state"
	// The plaintext of one shard, so a bunker can encrypt and sign it
	maxStateShard = 24 * 1024
	// Up to 256 shards
	maxStateLevel = 2
	// How long a deletion is remembered, for devices that were away
	tombstoneLife = 365 * 24 * time.Hour
	stateVersion  = 1
)

var stateDRE = regexp.MustCompile(`^ona/state(/[0-9a-f]{1,2})?$`)

// stateEntry: an entry's value (canonical JSON) and when it changed; Has
// false is a deletion.
type stateEntry struct {
	T   int64
	V   string
	Has bool
}

func (e stateEntry) MarshalJSON() ([]byte, error) {
	if !e.Has {
		return json.Marshal([]int64{e.T})
	}
	return []byte(fmt.Sprintf("[%d,%s]", e.T, e.V)), nil
}

func (e *stateEntry) UnmarshalJSON(b []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil || len(parts) < 1 || len(parts) > 2 {
		return errors.New("not a state entry")
	}
	if err := json.Unmarshal(parts[0], &e.T); err != nil || e.T < 0 {
		return errors.New("not a state entry's time")
	}
	if len(parts) == 2 {
		v, err := canonicalJSON(parts[1])
		if err != nil {
			return err
		}
		e.V, e.Has = v, true
	}
	return nil
}

func canonicalJSON(raw []byte) (string, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	return string(b), err
}

type stateShard struct {
	V int                   `json:"v"`
	E map[string]stateEntry `json:"e"`
}

// shardKnown: a shard as last read or written.
type shardKnown struct {
	event   string
	entries map[string]stateEntry
	foreign bool // unreadable (a newer Ona?): left alone
}

// flatten: the state as entries (key -> canonical JSON value).
func flatten(s inboxState) map[string]string {
	out := make(map[string]string, len(s.Marks)+len(s.Contacts)+len(s.Aliases)+len(s.Accepted)+len(s.Blocked)+len(s.Forgotten)+len(s.Extra)+2)
	put := func(k string, v any) {
		b, _ := json.Marshal(v)
		out[k] = string(b)
	}
	maps.Copy(out, s.Extra)
	if s.Address != "" {
		put("address", s.Address)
	}
	if s.Signature != "" {
		put("signature", s.Signature)
	}
	for k, v := range s.Contacts {
		put("c:"+k, v)
	}
	for k, v := range s.Aliases {
		put("alias:"+k, v)
	}
	for k, v := range s.Accepted {
		put("a:"+k, v)
	}
	for k, v := range s.Blocked {
		put("b:"+k, v)
	}
	for k, v := range s.Forgotten {
		put("f:"+k, v)
	}
	for k, v := range s.Folders {
		put("folder:"+k, v)
	}
	for k, v := range s.Bcc {
		put("bcc:"+k, v)
	}
	for id, m := range s.Marks {
		flags := 0
		if m.Read {
			flags |= 1
		}
		if m.Starred {
			flags |= 2
		}
		if m.Pinned {
			flags |= 4
		}
		put("m:"+id, []any{m.Folder, m.At, flags})
		if m.Folder == "archive" && m.Box != "" {
			put("box:"+id, m.Box)
		}
	}
	return out
}

// unflatten: the state from entries. Entries this version doesn't know are
// kept as they are, for the devices that do.
func unflatten(flat map[string]string, changed map[string]int64) inboxState {
	s := inboxState{Contacts: map[string]string{}, Aliases: map[string]string{}, Marks: map[string]Mark{}, Accepted: map[string]int64{},
		Blocked: map[string]int64{}, Forgotten: map[string]int64{}, Folders: map[string]string{}, Bcc: map[string][]string{}, Changed: changed}
	boxes := map[string]string{}
	for k, v := range flat {
		kind, key, _ := strings.Cut(k, ":")
		ok := false
		switch kind {
		case "address":
			ok = key == "" && json.Unmarshal([]byte(v), &s.Address) == nil
		case "signature":
			ok = key == "" && json.Unmarshal([]byte(v), &s.Signature) == nil && len(s.Signature) <= maxSignature
		case "c":
			var a string
			if ok = hexKeyRE.MatchString(key) && json.Unmarshal([]byte(v), &a) == nil && a != ""; ok {
				s.Contacts[key] = a
			}
		case "alias":
			var a string
			if ok = hexKeyRE.MatchString(key) && json.Unmarshal([]byte(v), &a) == nil && a != "" && utf8.RuneCountInString(a) <= maxAlias && cleanAlias(a) == a; ok {
				s.Aliases[key] = a
			}
		case "folder":
			var name string
			if ok = folderIDRE.MatchString(key) && json.Unmarshal([]byte(v), &name) == nil && name != ""; ok {
				s.Folders[key] = name
			}
		case "box":
			var id string
			if ok = sha256RE.MatchString(key) && json.Unmarshal([]byte(v), &id) == nil && folderIDRE.MatchString(id); ok {
				boxes[key] = id
			}
		case "bcc":
			var keys []string
			if ok = sha256RE.MatchString(key) && json.Unmarshal([]byte(v), &keys) == nil && len(keys) > 0 && len(keys) <= maxRecipients; ok {
				for _, k := range keys {
					ok = ok && hexKeyRE.MatchString(k)
				}
				if ok {
					s.Bcc[key] = keys
				}
			}
		case "a", "b", "f":
			var at int64
			if ok = hexKeyRE.MatchString(key) && json.Unmarshal([]byte(v), &at) == nil; ok {
				switch kind {
				case "a":
					s.Accepted[key] = at
				case "b":
					s.Blocked[key] = at
				default:
					s.Forgotten[key] = at
				}
			}
		case "m":
			var parts []json.RawMessage
			var m Mark
			var flags int
			if ok = sha256RE.MatchString(key) && json.Unmarshal([]byte(v), &parts) == nil && len(parts) == 3 &&
				json.Unmarshal(parts[0], &m.Folder) == nil && json.Unmarshal(parts[1], &m.At) == nil &&
				json.Unmarshal(parts[2], &flags) == nil; ok {
				switch m.Folder {
				case "", "archive", "trash", "deleted":
				default:
					ok = false
				}
				m.Read, m.Starred, m.Pinned = flags&1 != 0, flags&2 != 0, flags&4 != 0
				if ok && m != (Mark{}) {
					s.Marks[key] = m
				}
			}
		default:
			ok = false
		}
		if !ok {
			if s.Extra == nil {
				s.Extra = map[string]string{}
			}
			s.Extra[k] = v
		}
	}
	// A message is in a folder while it's archived and the folder is there
	for id, box := range boxes {
		if m, ok := s.Marks[id]; ok && m.Folder == "archive" && s.Folders[box] != "" {
			m.Box = box
			s.Marks[id] = m
		}
	}
	return s
}

// stamp gives every entry that changed since the last save the time now
// (later than its last change, so it wins over it), and drops old
// deletions. Callers hold mu.
func (in *Inbox) stamp() {
	flat := flatten(in.state)
	if in.state.Changed == nil {
		in.state.Changed = map[string]int64{}
	}
	now := time.Now().Unix()
	touch := func(k string) {
		t := now
		if last := in.state.Changed[k]; t <= last {
			t = last + 1
		}
		in.state.Changed[k] = t
		in.stateDirty = true
	}
	for k, v := range flat {
		if old, ok := in.savedFlat[k]; !ok || old != v {
			touch(k)
		}
	}
	for k := range in.savedFlat {
		if _, ok := flat[k]; !ok {
			touch(k)
		}
	}
	for k, t := range in.state.Changed {
		if _, ok := flat[k]; !ok && now-t > int64(tombstoneLife/time.Second) {
			delete(in.state.Changed, k)
		}
	}
	in.savedFlat = flat
}

// stateEntries: every entry with its time, deletions included. Callers hold
// mu, after stamp.
func (in *Inbox) stateEntries() map[string]stateEntry {
	out := make(map[string]stateEntry, len(in.state.Changed)+len(in.savedFlat))
	for k, v := range in.savedFlat {
		out[k] = stateEntry{T: in.state.Changed[k], V: v, Has: true}
	}
	for k, t := range in.state.Changed {
		if _, ok := out[k]; !ok {
			out[k] = stateEntry{T: t}
		}
	}
	return out
}

// newer: does entry e win over what's here? The later change wins; at the
// same time, a value over a deletion, then the larger value (so every
// device picks the same one).
func newer(e stateEntry, t int64, v string, has bool) bool {
	if e.T != t {
		return e.T > t
	}
	if e.Has != has {
		return e.Has
	}
	return e.Has && e.V > v
}

// mergeEntries takes in what's newer in entries, saves, and returns the
// local copies of messages another device deleted for good. Callers hold mu.
func (in *Inbox) mergeEntries(entries map[string]stateEntry) (wraps []nostr.Event, files []fileMeta, err error) {
	in.stamp() // changes not saved yet are local ones
	flat := maps.Clone(in.savedFlat)
	changed := false
	for k, e := range entries {
		v, has := flat[k]
		if !newer(e, in.state.Changed[k], v, has) {
			continue
		}
		if e.T > 0 {
			in.state.Changed[k] = e.T
		}
		if e.Has == has && e.V == v {
			continue
		}
		if e.Has {
			flat[k] = e.V
		} else {
			delete(flat, k)
		}
		changed = true
	}
	if !changed {
		return nil, nil, nil
	}
	old := in.state
	in.state = unflatten(flat, in.state.Changed)
	in.savedFlat = flatten(in.state)
	if in.state.Address != old.Address {
		in.selfCheck, in.lastRemote = nil, time.Time{}
	}
	for id, m := range in.state.Marks {
		if m.Folder != "deleted" || old.Marks[id].Folder == "deleted" {
			continue
		}
		wraps = append(wraps, in.localWraps[id]...)
		wraps = append(wraps, in.dropReactions(id)...)
		if f := in.messages[id].file; f != nil {
			files = append(files, *f)
		}
		delete(in.localWraps, id)
		delete(in.messages, id)
	}
	return wraps, files, writeJSONFile(in.statePath(), in.state)
}

// shardD: the d tag of key's shard at level (0 = a single shard).
func shardD(key string, level int) string {
	if level == 0 {
		return stateD
	}
	sum := sha256.Sum256([]byte(key))
	return stateD + "/" + hex.EncodeToString(sum[:])[:level]
}

func shardLevel(d string) int { return len(strings.TrimPrefix(strings.TrimPrefix(d, stateD), "/")) }

// syncState reads the shards that changed and merges them; publishState
// then writes what this device has that they don't.
func (in *Inbox) syncState(ctx context.Context, signer Signer) {
	ch, err := in.home.QueryEvents(ctx, nostr.Filter{Kinds: []int{kindAppData}, Authors: []string{signer.PublicKey()}, Limit: 1000})
	if err != nil {
		log.Printf("Reading the synced state: %v", err)
		return
	}
	var events []nostr.Event
	for ev := range ch {
		if stateDRE.MatchString(ev.Tags.GetD()) {
			events = append(events, *ev)
		}
	}
	for _, ev := range events {
		d := ev.Tags.GetD()
		in.mu.Lock()
		seen := in.shards[d].event == ev.ID
		if ev.CreatedAt > in.stateAt[d] {
			in.stateAt[d] = ev.CreatedAt
		}
		in.mu.Unlock()
		if seen {
			continue
		}
		known := shardKnown{event: ev.ID}
		if ev.Content != "" {
			if entries, err := openShard(ctx, signer, ev); err != nil {
				log.Printf("The synced state %s couldn't be read: %v", d, err)
				known.foreign = true
			} else {
				known.entries = entries
			}
		}
		in.mu.Lock()
		if in.signer != signer {
			in.mu.Unlock()
			return
		}
		wraps, files, err := in.mergeEntries(known.entries)
		in.shards[d] = known
		in.stateDirty = true // it may lack something here
		in.mu.Unlock()
		if err != nil {
			log.Printf("Saving the synced state: %v", err)
		}
		in.forgetFiles(files)
		for i := range wraps {
			if err := in.home.DeleteEvent(ctx, &wraps[i]); err != nil {
				log.Printf("Deleting a message another device deleted: %v", err)
			}
		}
	}
}

func openShard(ctx context.Context, signer Signer, ev nostr.Event) (map[string]stateEntry, error) {
	plain, err := signer.Decrypt(ctx, signer.PublicKey(), ev.Content)
	if err != nil {
		return nil, err
	}
	var s stateShard
	if err := json.Unmarshal([]byte(plain), &s); err != nil {
		return nil, err
	}
	if s.V != stateVersion {
		return nil, fmt.Errorf("version %d", s.V)
	}
	d := ev.Tags.GetD()
	for k := range s.E {
		if shardD(k, shardLevel(d)) != d {
			return nil, fmt.Errorf("%q doesn't belong in this shard", k)
		}
	}
	return s.E, nil
}

type shardWrite struct {
	d       string
	entries map[string]stateEntry // nil = blank it
	plain   []byte
}

// publishState writes the shards whose copy on home differs from this
// device's state, in as few shards as fit.
func (in *Inbox) publishState(ctx context.Context, signer Signer) {
	in.mu.Lock()
	if !in.stateDirty || in.publishing || in.signer != signer {
		in.mu.Unlock()
		return
	}
	in.stamp()
	all := in.stateEntries()
	level := 0
	for d, s := range in.shards {
		if len(s.entries) > 0 || s.foreign {
			level = max(level, shardLevel(d))
		}
	}
	var shards map[string]map[string]stateEntry
	var plains map[string][]byte
	for ; ; level++ {
		shards, plains = map[string]map[string]stateEntry{}, map[string][]byte{}
		for k, e := range all {
			d := shardD(k, level)
			if shards[d] == nil {
				shards[d] = map[string]stateEntry{}
			}
			shards[d][k] = e
		}
		fits := true
		for d, entries := range shards {
			plains[d], _ = json.Marshal(stateShard{V: stateVersion, E: entries})
			if len(plains[d]) > maxStateShard {
				fits = false
			}
		}
		if fits || level == maxStateLevel {
			break
		}
	}
	var writes []shardWrite
	for d, entries := range shards {
		known := in.shards[d]
		if known.foreign {
			continue
		}
		if len(plains[d]) > maxStateShard {
			log.Printf("The synced state %s is too large (%d bytes), so it isn't saved", d, len(plains[d]))
			continue
		}
		if !maps.Equal(known.entries, entries) {
			writes = append(writes, shardWrite{d, entries, plains[d]})
		}
	}
	for d, known := range in.shards {
		if _, ok := shards[d]; !ok && !known.foreign && len(known.entries) > 0 {
			writes = append(writes, shardWrite{d: d}) // from another layout
		}
	}
	in.stateDirty, in.publishing = false, len(writes) > 0
	in.mu.Unlock()
	if len(writes) == 0 {
		return
	}
	failed := false
	for _, w := range writes {
		ev, err := in.writeShard(ctx, signer, w)
		in.mu.Lock()
		if err != nil {
			failed = true
		} else if in.signer == signer {
			in.shards[w.d] = shardKnown{event: ev.ID, entries: w.entries}
		}
		in.mu.Unlock()
		if err != nil {
			log.Printf("Saving the synced state %s: %v", w.d, err)
		}
	}
	in.mu.Lock()
	in.publishing = false
	if failed {
		in.stateDirty = true // again on the next refresh
	}
	in.mu.Unlock()
}

func (in *Inbox) writeShard(ctx context.Context, signer Signer, w shardWrite) (nostr.Event, error) {
	content := ""
	if w.entries != nil {
		var err error
		if content, err = signer.Encrypt(ctx, signer.PublicKey(), string(w.plain)); err != nil {
			return nostr.Event{}, err
		}
	}
	in.mu.Lock()
	at := nostr.Now()
	if last := in.stateAt[w.d]; at <= last {
		at = last + 1
	}
	in.stateAt[w.d] = at
	in.mu.Unlock()
	ev := nostr.Event{Kind: kindAppData, CreatedAt: at, Content: content, Tags: nostr.Tags{{"d", w.d}}}
	if err := signer.Sign(ctx, &ev); err != nil {
		return ev, err
	}
	return ev, in.home.ReplaceEvent(ctx, &ev)
}
