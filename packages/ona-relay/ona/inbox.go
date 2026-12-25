package ona

// The inbox: read and send Ona messages with the key in Clau. Messages
// addressed to the owner are read from home (on the Umbrel, straight from
// the relay's store), and from the owner's other inbox relays (the inbox=
// list in their _nostr record, such as wss://nos.lol) after signing in there. Every
// message is opened through Clau (two NIP-44 decryptions per message). The
// opened messages are kept in memory only: on disk there are only the
// encrypted gift wraps, as before.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip13"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// Where to look for a key's kind 10050 inbox list when nothing else says
var defaultRelays = []string{"wss://relay.primal.net", "wss://nos.lol", "wss://relay.snort.social"}

const (
	unwrapWorkers = 4
	relayWait     = 20 * time.Second
	// The most proof of work Ona computes for a recipient's relay
	maxPowBits = 24
	// Reading other relays signs in through Clau, so not on every look
	remoteEvery = 5 * time.Minute
	localEvery  = 10 * time.Second
	// or after the first time one couldn't be read
	remoteSoon = 20 * time.Second
)

type Message struct {
	ID        string   `json:"id"`
	From      string   `json:"from"`
	To        []string `json:"to"`
	Subject   string   `json:"subject,omitempty"`
	Content   string   `json:"content"`
	CreatedAt int64    `json:"createdAt"`
	ReplyTo   string   `json:"replyTo,omitempty"`
	// Of To, those marked Cc'd; and on your own messages, who you Bcc'd
	// (from your state). cc.go
	Cc  []string `json:"cc,omitempty"`
	Bcc []string `json:"bcc,omitempty"`
	// Its font and text size ("" for Ona's own and the usual)
	Font     string `json:"font,omitempty"`
	FontSize string `json:"fontSize,omitempty"`
	// A file message (kind 15): what the page sees of it, and how to open it
	File *Attachment `json:"file,omitempty"`
	file *fileMeta
	// The address the sender gives in it, not confirmed (naming.go)
	claim string
	// Its custom emoji, name -> picture address (emoji.go); the page gets
	// name -> picture id, for the pictures Ona has
	emoji map[string]string
	Emoji map[string]string `json:"emoji,omitempty"`
}

func messageFrom(rumor nostr.Event) Message {
	m := Message{ID: rumor.ID, From: rumor.PubKey, To: []string{}, Content: rumor.Content, CreatedAt: int64(rumor.CreatedAt), emoji: emojiTags(rumor.Tags)}
	if rumor.Kind == kindFileMessage {
		m.Content = ""
		if f, ok := fileFromTags(rumor.Content, rumor.Tags); ok {
			a := f.Attachment
			m.file, m.File = &f, &a
		} else {
			m.Content = "(A file that can't be opened: it isn't encrypted the way NIP-17 says.)"
		}
	}
	for _, tag := range rumor.Tags {
		if len(tag) < 2 {
			continue
		}
		switch tag[0] {
		case "p":
			if hexKeyRE.MatchString(tag[1]) && !contains(m.To, tag[1]) {
				m.To = append(m.To, tag[1])
				if len(tag) >= 4 && tag[3] == ccMarker {
					m.Cc = append(m.Cc, tag[1])
				}
			}
		case fontTag:
			if messageFonts[tag[1]] {
				m.Font = tag[1]
			}
		case fontSizeTag:
			if messageFontSizes[tag[1]] {
				m.FontSize = tag[1]
			}
		case "subject":
			m.Subject = tag[1]
		case "e":
			if m.ReplyTo == "" {
				m.ReplyTo = tag[1]
			}
		case addressTag:
			m.claim = strings.TrimSpace(tag[1])
		}
	}
	return m
}

// inboxState is <data>/inbox.json: your address, the names you know, and
// each message's folder, read and starred marks (marks.go).
type inboxState struct {
	Address string `json:"address"`
	// Added to the end of new messages and replies, after a "-- " line
	Signature string `json:"signature,omitempty"`
	// Public key (hex) -> the Handshake address it was confirmed for
	Contacts map[string]string `json:"contacts"`
	// Public key (hex) -> your alias for that person (aliases.go)
	Aliases map[string]string `json:"aliases,omitempty"`
	// Rumor id -> its marks
	Marks map[string]Mark `json:"marks,omitempty"`
	// Senders accepted out of Requests -> when
	Accepted map[string]int64 `json:"accepted,omitempty"`
	// Blocked senders -> when; their mail goes to Trash
	Blocked map[string]int64 `json:"blocked,omitempty"`
	// People you forgot -> when; their mail from before doesn't count (senders.go)
	Forgotten map[string]int64 `json:"forgotten,omitempty"`
	// Your folders inside Archive: id -> name (folders.go)
	Folders map[string]string `json:"folders,omitempty"`
	// Message you sent -> who you Bcc'd on it (cc.go)
	Bcc map[string][]string `json:"bcc,omitempty"`
	// When each entry last changed, deletions included (state.go)
	Changed map[string]int64 `json:"changed,omitempty"`
	// Entries from a newer Ona on another device, kept for it
	Extra map[string]string `json:"extra,omitempty"`
}

// Home is your own relay as the inbox uses it: where your mail is kept and
// your drafts are saved. On the Umbrel that's the relay in the same program
// (its store); an app elsewhere reaches your relay over the network.
type Home interface {
	QueryEvents(ctx context.Context, filter nostr.Filter) (chan *nostr.Event, error)
	ReplaceEvent(ctx context.Context, ev *nostr.Event) error
	DeleteEvent(ctx context.Context, ev *nostr.Event) error
	// Deliver keeps a gift wrap for one of its owners, as if it had arrived
	// over the relay
	Deliver(ctx context.Context, wrap *nostr.Event) error
	// IsOwner: does it keep mail for this key?
	IsOwner(pubkey string) bool
}

type Inbox struct {
	dataDir string
	lookup  LookupTXT
	home    Home
	// Your relay's public address ("" = not set): sending there means
	// delivering to home, and reading it is reading home
	ownURL string
	// A name's addresses, for the address check (nil = the system's resolver)
	lookupIP func(ctx context.Context, host string) ([]net.IP, error)
	// Replaceable in tests
	connect func(ctx context.Context, dataDir, link string, onAuth func(string)) (Signer, error)
	// HandshakeSynced, if set, says whether Handshake lookups can be answered
	// yet; until then a refresh is waiting for it (Ona on a phone, which
	// syncs the chain's headers itself when it starts)
	HandshakeSynced func() bool

	current atomic.Value // signerBox: the signer, for Signer
	mu      sync.Mutex
	signer  Signer
	testKey bool // signer is ONA_NSEC, not Clau
	// Called once Clau is connected with a new link (the Umbrel forgets a
	// secret key it kept then)
	clauConnected func()
	state         inboxState
	connecting    bool
	authURL       string
	connectErr    string
	selfCheck     *Resolution
	messages      map[string]Message      // by rumor id
	reactions     map[string]Reaction     // by rumor id (reactions.go)
	withdrawn     map[string][]withdrawal // reaction id -> the rumors taking it back
	pictures      map[string]picture      // custom emoji, by picture id (emoji.go)
	pictureTried  map[string]time.Time    // picture id -> when fetching it last failed
	pictureBytes  int
	avatars       map[string]avatarSeen // key -> the picture its record gave (avatars.go)
	avatarsDirty  bool
	kept          keptWraps // what each public relay kept for you (relaykeep.go)
	keptDirty     bool
	opened        map[string]bool            // wrap ids already opened (or failed)
	localWraps    map[string][]nostr.Event   // rumor id -> its wraps in this relay's store
	drafts        map[string]Draft           // by draft id (drafts.go)
	draftEvent    map[string]string          // draft id -> the event last opened or saved
	draftAt       map[string]nostr.Timestamp // draft id -> its last created_at
	uploads       map[string]fileMeta        // files to send, by id (files.go)
	uploadRemote  bool                       // put them on home with Blossom (blossom.go)
	uploadTo      []string                   // or on these Blossom servers, the first that takes them
	savedFlat     map[string]string          // the state as last saved, as entries (state.go)
	shards        map[string]shardKnown      // the synced state on home, by d tag
	stateAt       map[string]nostr.Timestamp // d tag -> its last created_at
	stateDirty    bool                       // something to compare with home
	cacheKey      []byte                     // opened mail kept between runs (cache.go)
	cache         map[string]nostr.Event     // wrap id -> its message
	cacheDirty    bool
	publishing    bool
	lastExpire    time.Time
	failed        int
	refreshing    bool
	progress      [2]int // done, total
	stage         string // what a refresh is doing: "home", "address", "relays", "opening", "senders" or "finishing"
	relaysRead    [2]int // inbox relays read, of how many
	relayErrors   map[string]string
	lastLocal     time.Time
	lastRemote    time.Time
	refreshDone   chan struct{}
	checks        map[string]senderCheck // sender -> how their name was last checked (naming.go)
	saved         map[string]savedName   // address -> its record, as last proven (savednames.go)
	rechecking    bool                   // your own name is being looked up in the background
}

// NewInbox: the inbox kept in dataDir (inbox.json), resolving addresses
// with lookup, for your relay home at ownURL.
func NewInbox(dataDir string, lookup LookupTXT, home Home, ownURL string) (*Inbox, error) {
	in := &Inbox{dataDir: dataDir, lookup: lookup, home: home, ownURL: normalizeURL(ownURL),
		state: inboxState{Contacts: map[string]string{}, Marks: map[string]Mark{}, Accepted: map[string]int64{}, Blocked: map[string]int64{}, Forgotten: map[string]int64{}, Folders: map[string]string{}}}
	in.connect = func(ctx context.Context, dataDir, link string, onAuth func(string)) (Signer, error) {
		return ConnectBunker(ctx, dataDir, link, onAuth)
	}
	in.reset()
	data, err := os.ReadFile(in.statePath())
	if err == nil {
		if err := json.Unmarshal(data, &in.state); err != nil {
			return nil, fmt.Errorf("inbox.json: %w", err)
		}
		if in.state.Contacts == nil {
			in.state.Contacts = map[string]string{}
		}
		if in.state.Marks == nil {
			in.state.Marks = map[string]Mark{}
		}
		if in.state.Accepted == nil {
			in.state.Accepted = map[string]int64{}
		}
		if in.state.Blocked == nil {
			in.state.Blocked = map[string]int64{}
		}
		if in.state.Forgotten == nil {
			in.state.Forgotten = map[string]int64{}
		}
		if in.state.Folders == nil {
			in.state.Folders = map[string]string{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if in.state.Changed == nil {
		in.state.Changed = map[string]int64{}
	}
	// Entries another device's newer Ona sent before this one knew them: it
	// may know them now
	if len(in.state.Extra) > 0 {
		in.state = unflatten(flatten(in.state), in.state.Changed)
	}
	in.savedFlat = flatten(in.state)
	return in, nil
}

func (in *Inbox) statePath() string { return filepath.Join(in.dataDir, "inbox.json") }

// reset forgets every opened message (a new signer, or none). Callers hold mu
// or haven't shared in yet.
func (in *Inbox) reset() {
	in.messages, in.opened, in.relayErrors = map[string]Message{}, map[string]bool{}, map[string]string{}
	in.localWraps = map[string][]nostr.Event{}
	in.reactions, in.withdrawn = map[string]Reaction{}, map[string][]withdrawal{}
	in.pictures, in.pictureTried, in.pictureBytes = map[string]picture{}, map[string]time.Time{}, 0
	in.drafts, in.draftEvent, in.draftAt = map[string]Draft{}, map[string]string{}, map[string]nostr.Timestamp{}
	in.uploads = map[string]fileMeta{}
	in.shards, in.stateAt, in.stateDirty = map[string]shardKnown{}, map[string]nostr.Timestamp{}, true
	in.failed, in.progress, in.lastLocal, in.lastRemote, in.selfCheck = 0, [2]int{}, time.Time{}, time.Time{}, nil
}

// saveState writes inbox.json, noting what changed for your other devices.
// Callers hold mu.
func (in *Inbox) saveState() error {
	in.stamp()
	return writeJSONFile(in.statePath(), in.state)
}

// UseSigner switches to signer (nil = none).
func (in *Inbox) UseSigner(signer Signer) { in.useSigner(signer, false) }

// UseTestKey signs with a test key (ONA_NSEC) instead of Clau. Connecting
// and disconnecting Clau are refused while it's set.
func (in *Inbox) UseTestKey(signer Signer) { in.useSigner(signer, true) }

func (in *Inbox) useSigner(signer Signer, testKey bool) {
	in.mu.Lock()
	old := in.signer
	in.signer, in.testKey = signer, testKey
	in.current.Store(signerBox{signer})
	in.reset()
	in.loadCache()
	in.mu.Unlock()
	if closer, ok := old.(interface{ Close() }); ok && old != signer {
		closer.Close()
	}
}

// Signer: the signer in use (nil = none). It doesn't wait for the inbox's
// lock, so a Home may call it from anywhere.
func (in *Inbox) Signer() Signer {
	if s, ok := in.current.Load().(signerBox); ok {
		return s.Signer
	}
	return nil
}

// signerForgotten: has the signer said it doesn't know Ona any more?
func signerForgotten(s Signer) bool {
	f, ok := s.(interface{ Forgotten() bool })
	return ok && f.Forgotten()
}

// signerBox lets an atomic.Value hold a nil signer too.
type signerBox struct{ Signer }

func normalizeURL(u string) string {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if at := strings.Index(u, "://"); at > 0 {
		return strings.ToLower(u[:at+3]) + strings.ToLower(u[at+3:])
	}
	return u
}

func (in *Inbox) isOwnRelay(u string) bool { return in.ownURL != "" && normalizeURL(u) == in.ownURL }

// ---------- connecting Clau ----------

// Connect starts connecting with a bunker:// link; Status shows how it goes.
func (in *Inbox) Connect(link string) error {
	parsed, err := ParseBunkerLink(link)
	if err != nil {
		return err
	}
	in.mu.Lock()
	if in.testKey {
		in.mu.Unlock()
		return errTestKey
	}
	if in.connecting {
		in.mu.Unlock()
		return errors.New("already connecting: wait for that to finish")
	}
	in.connecting, in.authURL, in.connectErr = true, "", ""
	in.mu.Unlock()
	// The log names the signer's relays, never the link's secret
	log.Printf("Connecting Clau through %s", strings.Join(parsed.Relays, ", "))
	start := time.Now()
	go func() {
		signer, err := in.connect(context.Background(), in.dataDir, link, func(url string) {
			log.Printf("Clau asks for approval (%s)", authHost(url))
			in.mu.Lock()
			in.authURL = url
			in.mu.Unlock()
		})
		in.mu.Lock()
		in.connecting, in.authURL = false, ""
		if err != nil {
			in.connectErr = err.Error()
		}
		in.mu.Unlock()
		if err != nil {
			log.Printf("Connecting Clau failed after %s: %v", time.Since(start).Round(time.Second), err)
		} else {
			log.Printf("Clau connected after %s", time.Since(start).Round(time.Second))
		}
		if err == nil {
			in.UseSigner(signer)
			in.mu.Lock()
			done := in.clauConnected
			in.mu.Unlock()
			if done != nil {
				done()
			}
			in.StartRefresh(true)
		}
	}()
	return nil
}

// authHost: an approval URL's host, for the log (its path can carry a token)
func authHost(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return "a link that isn't a web address"
}

// OnClauConnected: f runs each time Clau is connected with a new link.
func (in *Inbox) OnClauConnected(f func()) {
	in.mu.Lock()
	in.clauConnected = f
	in.mu.Unlock()
}

// UsesTestKey: is Ona signing with the test key in ONA_NSEC?
func (in *Inbox) UsesTestKey() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.testKey
}

// ErrTestKey: what changing the signer says while ONA_NSEC is set.
var ErrTestKey = errTestKey

var errTestKey = errors.New("Ona signs with the test key in ONA_NSEC: remove it and restart to use Clau")

func (in *Inbox) Disconnect() error {
	in.mu.Lock()
	testKey := in.testKey
	in.mu.Unlock()
	if testKey {
		return errTestKey
	}
	in.UseSigner(nil)
	return ForgetBunker(in.dataDir)
}

// ---------- your address and contacts ----------

// SetAddress checks that address names the signer's key (with DNSSEC) and
// keeps it; its inbox relays are read too. "" forgets it.
func (in *Inbox) SetAddress(ctx context.Context, address string) (Resolution, error) {
	in.mu.Lock()
	signer := in.signer
	in.mu.Unlock()
	if strings.TrimSpace(address) == "" {
		in.mu.Lock()
		defer in.mu.Unlock()
		in.state.Address, in.selfCheck = "", nil
		return Resolution{}, in.saveState()
	}
	if signer == nil {
		return Resolution{}, errors.New("connect Clau first")
	}
	res := in.resolvePatiently(ctx, address)
	if !res.OK {
		return res, errors.New(lookupProblem(strings.TrimSpace(address), res))
	}
	if res.PubKey != signer.PublicKey() {
		return res, fmt.Errorf("%s names the key %s, but Clau signs as %s. Use the address whose record has your key.", res.Address, shortKey(res.PubKey), shortKey(signer.PublicKey()))
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.state.Address, in.selfCheck = res.Address, &res
	in.notePicture(res.PubKey, res)
	in.lastRemote = time.Time{}
	return res, in.saveState()
}

// The longest signature: a few lines, well inside a state shard
const maxSignature = 2000

// SetSignature keeps the signature for new messages and replies, on every
// device that opens this inbox. An empty one removes it.
func (in *Inbox) SetSignature(signature string) error {
	signature = strings.TrimRight(strings.ReplaceAll(signature, "\r\n", "\n"), " \t\n")
	signature = strings.TrimLeft(signature, "\n")
	if len(signature) > maxSignature {
		return fmt.Errorf("a signature can have up to %d characters; this one has %d", maxSignature, len(signature))
	}
	if !utf8.ValidString(signature) {
		return errors.New("the signature isn't valid text")
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.state.Signature = signature
	return in.saveState()
}

// NameContact confirms that address names pubkey (with DNSSEC) and keeps the
// name for showing that key. An empty address forgets the name.
func (in *Inbox) NameContact(ctx context.Context, pubkey, address string) (Resolution, error) {
	if strings.TrimSpace(address) == "" {
		if !hexKeyRE.MatchString(pubkey) {
			return Resolution{}, errors.New("that isn't a key")
		}
		in.mu.Lock()
		defer in.mu.Unlock()
		delete(in.state.Contacts, pubkey)
		return Resolution{}, in.saveState()
	}
	res := in.resolvePatiently(ctx, address)
	if !res.OK {
		return res, errors.New(lookupProblem(strings.TrimSpace(address), res))
	}
	if res.PubKey != pubkey {
		return res, fmt.Errorf("%s names another key (%s), so this sender isn't %s.", res.Address, shortKey(res.PubKey), res.Address)
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.state.Contacts[pubkey] = res.Address
	in.noted(pubkey)
	in.notePicture(pubkey, res)
	return res, in.saveState()
}

func shortKey(hex string) string {
	npub, err := nip19.EncodePublicKey(hex)
	if err != nil || len(npub) < 20 {
		return hex
	}
	return npub[:12] + "…" + npub[len(npub)-6:]
}

// ---------- reading ----------

// StartRefresh opens new messages in the background; remote also reads the
// other inbox relays. It does nothing if a refresh is running.
func (in *Inbox) StartRefresh(remote bool) <-chan struct{} {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.refreshing {
		return in.refreshDone
	}
	done := make(chan struct{})
	if in.signer == nil {
		close(done)
		return done
	}
	in.refreshing, in.refreshDone, in.progress, in.stage, in.relaysRead = true, done, [2]int{}, "home", [2]int{}
	signer := in.signer
	go func() {
		defer close(done)
		in.refresh(signer, remote)
		in.mu.Lock()
		in.refreshing, in.stage = false, ""
		in.mu.Unlock()
	}()
	return done
}

// Tick refreshes when it's time: the store often, other relays now and then.
func (in *Inbox) Tick() {
	in.mu.Lock()
	local, remote := time.Since(in.lastLocal) > localEvery, time.Since(in.lastRemote) > remoteEvery
	in.mu.Unlock()
	if local || remote {
		in.StartRefresh(remote)
	}
	in.expireTrash()
}

func (in *Inbox) refresh(signer Signer, remote bool) {
	ctx := context.Background()
	me := signer.PublicKey()
	filter := nostr.Filter{Kinds: []int{kindGiftWrap}, Tags: nostr.TagMap{"p": {me}}}
	wraps := map[string]nostr.Event{}
	local := map[string]bool{}

	// This relay's store
	if ch, err := in.home.QueryEvents(ctx, nostr.Filter{Kinds: filter.Kinds, Tags: filter.Tags, Limit: 100_000}); err == nil {
		for ev := range ch {
			wraps[ev.ID] = *ev
			local[ev.ID] = true
		}
	}
	in.loadDrafts(ctx, signer)
	in.syncState(ctx, signer)
	in.mu.Lock()
	in.lastLocal = time.Now()
	address := in.state.Address
	if remote && address != "" {
		in.stage = "address"
	}
	in.mu.Unlock()

	// Your other inbox relays, from your record
	if remote {
		var relays []string
		if address != "" {
			res := in.ownRecord(ctx, signer, address)
			if res.OK && res.PubKey == me {
				for _, r := range res.Inbox {
					if !in.isOwnRelay(r) {
						relays = append(relays, r)
					}
				}
			}
		}
		errs := map[string]string{}
		in.mu.Lock()
		in.stage, in.relaysRead = "relays", [2]int{0, len(relays)}
		in.mu.Unlock()
		var emu sync.Mutex
		var wg sync.WaitGroup
		for _, r := range relays {
			wg.Add(1)
			go func(r string) {
				defer wg.Done()
				events, err := fetchWraps(ctx, r, signer, filter)
				in.mu.Lock()
				in.relaysRead[0]++
				in.mu.Unlock()
				emu.Lock()
				defer emu.Unlock()
				if err != nil {
					errs[r] = err.Error()
				}
				for _, ev := range events {
					wraps[ev.ID] = ev
				}
				if err == nil {
					in.noteKept(me, r, events)
				}
			}(r)
		}
		wg.Wait()
		in.saveKept()
		in.mu.Lock()
		first := len(errs) > 0 && len(in.relayErrors) == 0
		in.relayErrors, in.lastRemote = errs, time.Now()
		if first { // perhaps the network is only coming up
			in.lastRemote = in.lastRemote.Add(remoteSoon - remoteEvery)
		}
		in.mu.Unlock()
	}

	// Open the new ones
	var todo []nostr.Event
	in.mu.Lock()
	for id, w := range wraps {
		if !in.opened[id] {
			todo = append(todo, w)
		}
	}
	in.progress, in.stage = [2]int{0, len(todo)}, "opening"
	in.mu.Unlock()
	jobs := make(chan nostr.Event)
	blockedNew := false
	var wg sync.WaitGroup
	for i := 0; i < unwrapWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for w := range jobs {
				in.mu.Lock()
				rumor, cached := in.cache[w.ID]
				in.mu.Unlock()
				var err error
				if !cached {
					rumor, err = Unwrap(ctx, signer, w)
				}
				in.mu.Lock()
				if in.signer != signer {
					in.mu.Unlock()
					continue // switched signer meanwhile
				}
				if err == nil && !cached && in.cacheKey != nil {
					in.cache[w.ID], in.cacheDirty = rumor, true
				}
				in.opened[w.ID] = true
				in.progress[0]++
				stale := false
				switch {
				case err != nil:
					in.failed++
				case in.reactionGone(rumor):
					stale = local[w.ID] // its message was deleted for good
				case rumor.Kind == kindReaction || rumor.Kind == kindDeletion:
					if in.keepReaction(rumor) && local[w.ID] {
						in.localWraps[rumor.ID] = append(in.localWraps[rumor.ID], w)
					}
				case rumor.Kind != kindPrivateMessage && rumor.Kind != kindFileMessage:
				case in.state.Marks[rumor.ID].Folder == "deleted":
					stale = local[w.ID] // deleted for good, but a copy is still here
				default:
					m := messageFrom(rumor)
					in.messages[rumor.ID] = m
					if m.From != signer.PublicKey() && in.trashIfBlocked(m) {
						blockedNew = true
					}
					if local[w.ID] {
						in.localWraps[rumor.ID] = append(in.localWraps[rumor.ID], w)
					}
				}
				in.mu.Unlock()
				if stale {
					if err := in.home.DeleteEvent(ctx, &w); err != nil {
						log.Printf("Deleting a message's leftover copy: %v", err)
					}
				}
			}
		}()
	}
	for _, w := range todo {
		jobs <- w
	}
	close(jobs)
	wg.Wait()
	in.mu.Lock()
	in.stage = "senders"
	in.mu.Unlock()
	if blockedNew {
		in.mu.Lock()
		if err := in.saveState(); err != nil {
			log.Printf("Saving the Trash marks of blocked senders' mail: %v", err)
		}
		in.mu.Unlock()
	}
	in.saveCache(signer)
	in.checkSenders(ctx, signer)
	in.mu.Lock()
	in.stage = "finishing"
	in.mu.Unlock()
	in.checkAvatars(ctx, signer)
	in.fetchPictures(ctx, signer)
	in.publishState(ctx, signer)
}

// fetchWraps reads the wraps for the signer's key from one relay, signing in.
func fetchWraps(ctx context.Context, url string, signer Signer, filter nostr.Filter) ([]nostr.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, relayWait)
	defer cancel()
	conn, err := DialRelay(ctx, url)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	// Ona's relays ask for a sign-in when you read (their challenge came on
	// connect); public ones mostly don't, so nothing waits for one up front.
	// A relay that sent a challenge and answered with nothing may keep wraps
	// for signed-in readers only, so it's asked again signed in.
	events, err := conn.Query(ctx, filter)
	if isAuthRequired(err) || (err == nil && len(events) == 0 && conn.Challenged()) {
		if err := conn.SignIn(ctx, signer, 3*time.Second); err != nil {
			return nil, fmt.Errorf("signing in: %w", err)
		}
		events, err = conn.Query(ctx, filter)
	}
	return events, err
}

// ---------- status ----------

type InboxStatus struct {
	Connected  bool   `json:"connected"`
	PubKey     string `json:"pubkey,omitempty"`
	Npub       string `json:"npub,omitempty"`
	IsOwner    bool   `json:"isOwner"`
	Connecting bool   `json:"connecting"`
	AuthURL    string `json:"authUrl,omitempty"`
	ConnectErr string `json:"connectError,omitempty"`
	TestKey    bool   `json:"testKey,omitempty"`
	// The signer answered that it doesn't know Ona any more (Clau forgot
	// it): nothing opens or sends until it's connected again
	SignerForgotten bool            `json:"signerForgotten,omitempty"`
	Marks           map[string]Mark `json:"marks"`
	Drafts          []Draft         `json:"drafts"`
	Address         string          `json:"address"`
	Signature       string          `json:"signature"`
	AddressOK       *bool           `json:"addressOk,omitempty"`
	AddressWhy      string          `json:"addressReason,omitempty"`
	Refreshing      bool            `json:"refreshing"`
	// What the refresh is doing: "handshake" (waiting for the Handshake
	// chain), "home", "address", "relays", "opening", "senders" (checking
	// the names of who wrote) or "finishing" (custom emoji, the synced state)
	Stage string `json:"stage,omitempty"`
	// Your record's picture (pic=), and the pictures Ona has of you and the
	// people you know, by key: picture ids (avatars.go)
	Picture string            `json:"picture,omitempty"`
	Avatars map[string]string `json:"avatars"`
	// Inbox relays read, of how many, while Stage is "relays"
	Relays   [2]int `json:"relays"`
	Progress [2]int `json:"progress"`
	// When your relay was last read (Unix seconds; 0 before the first time)
	CheckedAt   int64             `json:"checkedAt,omitempty"`
	Failed      int               `json:"failed"`
	RelayErrors map[string]string `json:"relayErrors"`
	Contacts    map[string]string `json:"contacts"`
	// Your aliases for people, by key (aliases.go)
	Aliases map[string]string `json:"aliases"`
	// Senders whose mail goes to the Inbox; the rest goes to Requests
	Known map[string]bool `json:"known"`
	// Blocked senders, whose mail goes to Trash
	Blocked map[string]bool `json:"blocked"`
	// Senders you accepted out of Requests -> when
	Accepted map[string]int64 `json:"accepted"`
	// People you forgot -> when: their messages from before don't list them
	Forgotten map[string]int64 `json:"forgotten"`
	// Your folders inside Archive: id -> name
	Folders map[string]string `json:"folders"`
	// Senders without a name that names their key, whose mail waits in
	// Unverified -> why ("" while it's being checked)
	Unverified map[string]string `json:"unverified"`
	Messages   []Message         `json:"messages"`
	// Each person's reaction to each message, the oldest first
	Reactions []Reaction `json:"reactions"`
}

// selfName is what the last check of your address found, for the key you
// sign with: nil before a check. The caller holds in.mu.
func (in *Inbox) selfName(pubkey string) (ok *bool, why, picture string) {
	if in.selfCheck == nil || in.state.Address == "" {
		return nil, "", ""
	}
	good := in.selfCheck.OK && in.selfCheck.PubKey == pubkey
	if good {
		picture = in.selfCheck.Picture
	}
	if !in.selfCheck.OK {
		why = in.selfCheck.Reason
	} else if !good {
		why = fmt.Sprintf("%s now names another key (%s).", in.state.Address, shortKey(in.selfCheck.PubKey))
	}
	return &good, why, picture
}

// NameStatus is who you are, without the mail: what the settings page shows
type NameStatus struct {
	Connected  bool   `json:"connected"`
	PubKey     string `json:"pubkey,omitempty"`
	Npub       string `json:"npub,omitempty"`
	Address    string `json:"address,omitempty"`
	AddressOK  *bool  `json:"addressOk,omitempty"`
	AddressWhy string `json:"addressReason,omitempty"`
}

// Name is the key you sign with and the name it goes by
func (in *Inbox) Name() NameStatus {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.signer == nil {
		return NameStatus{}
	}
	s := NameStatus{Connected: true, PubKey: in.signer.PublicKey(), Address: in.state.Address}
	s.Npub, _ = nip19.EncodePublicKey(s.PubKey)
	s.AddressOK, s.AddressWhy, _ = in.selfName(s.PubKey)
	return s
}

func (in *Inbox) Status() InboxStatus {
	in.mu.Lock()
	defer in.mu.Unlock()
	s := InboxStatus{Connecting: in.connecting, AuthURL: in.authURL, ConnectErr: in.connectErr, Address: in.state.Address, Signature: in.state.Signature,
		Refreshing: in.refreshing, Stage: in.stage, Relays: in.relaysRead, Progress: in.progress, Failed: in.failed, RelayErrors: map[string]string{},
		Contacts: map[string]string{}, Aliases: map[string]string{}, Known: map[string]bool{}, Blocked: map[string]bool{}, Accepted: map[string]int64{}, Forgotten: map[string]int64{}, Folders: map[string]string{}, Unverified: map[string]string{}, Messages: []Message{}, Reactions: []Reaction{}, Avatars: map[string]string{}, Marks: map[string]Mark{}, Drafts: in.draftList()}
	if !in.lastLocal.IsZero() {
		s.CheckedAt = in.lastLocal.Unix()
	}
	for k, v := range in.relayErrors {
		s.RelayErrors[k] = v
	}
	// The steps that look up Handshake names: your address, your relays,
	// senders' names, and your own relay (public relays are ICANN names)
	lookingUp := s.Stage == "address" || s.Stage == "relays" || s.Stage == "senders" || (s.Stage == "home" && in.ownURL != "")
	if lookingUp && in.HandshakeSynced != nil && !in.HandshakeSynced() {
		s.Stage = "handshake"
	}
	for k, v := range in.state.Contacts {
		s.Contacts[k] = v
	}
	var senders map[string]bool // whose custom emoji show
	if in.signer != nil {
		s.Connected, s.PubKey, s.TestKey = true, in.signer.PublicKey(), in.testKey
		s.SignerForgotten = signerForgotten(in.signer)
		s.Npub, _ = nip19.EncodePublicKey(s.PubKey)
		s.IsOwner = in.home.IsOwner(s.PubKey)
		s.Known = in.knownSenders(s.PubKey)
		s.Unverified = in.unverified(s.PubKey)
		for k := range in.state.Blocked {
			s.Blocked[k] = true
		}
		for k, at := range in.state.Accepted {
			s.Accepted[k] = at
		}
		for k, at := range in.state.Forgotten {
			s.Forgotten[k] = at
		}
		for k, name := range in.state.Folders {
			s.Folders[k] = name
		}
		for k, alias := range in.state.Aliases {
			s.Aliases[k] = alias
		}
		s.Reactions = in.liveReactions(s.PubKey)
		senders = in.pictureSenders(s.PubKey)
		for k, u := range in.avatarURLs(senders) {
			if _, ok := in.pictures[pictureID(u)]; ok {
				s.Avatars[k] = pictureID(u)
			}
		}
		for i, r := range s.Reactions {
			if r.Image != "" && senders[r.From] {
				if _, ok := in.pictures[pictureID(r.Image)]; ok {
					s.Reactions[i].Picture = pictureID(r.Image)
				}
			}
		}
	}
	s.AddressOK, s.AddressWhy, s.Picture = in.selfName(s.PubKey)
	for id, m := range in.messages {
		mark := in.state.Marks[id]
		if mark.Folder == "deleted" {
			continue
		}
		m.Emoji = in.readyPictures(m.emoji, m.From, senders)
		if m.From == s.PubKey {
			m.Bcc = in.state.Bcc[id]
		}
		s.Messages = append(s.Messages, m)
		if mark != (Mark{}) {
			s.Marks[id] = mark
		}
	}
	sort.Slice(s.Messages, func(i, j int) bool {
		if s.Messages[i].CreatedAt != s.Messages[j].CreatedAt {
			return s.Messages[i].CreatedAt < s.Messages[j].CreatedAt
		}
		return s.Messages[i].ID < s.Messages[j].ID
	})
	return s
}

// ---------- sending ----------

type SendRequest struct {
	To string `json:"to"`
	// Recipients everyone sees, marked Cc'd, and ones nobody else sees (cc.go)
	Cc      string `json:"cc"`
	Bcc     string `json:"bcc"`
	Subject string `json:"subject"`
	// The message's font and text size: "" or a name cc.go knows
	Font     string `json:"font"`
	FontSize string `json:"fontSize"`
	Text     string `json:"text"`
	ReplyTo  string `json:"replyTo"`
	// The draft this was written in, deleted once it's sent
	Draft string `json:"draft"`
	// Attachments, by the ids Upload gave them
	Files []string `json:"files"`
}

type RelayResult struct {
	Relay   string `json:"relay"`
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

type Delivery struct {
	Label   string        `json:"label"`
	PubKey  string        `json:"pubkey"`
	Source  string        `json:"source"`
	Results []RelayResult `json:"results"`
}

type SendResult struct {
	ID         string     `json:"id"`
	Delivered  bool       `json:"delivered"`
	Deliveries []Delivery `json:"deliveries"`
}

type recipient struct {
	label, pubkey, source, address string
	inbox                          []string
	// "", "cc" or "bcc"
	role string
}

// splitTargets: addresses, npubs or hex keys, separated by commas or spaces
func splitTargets(text string) []string {
	var out []string
	for _, t := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		if !contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// findRecipient: Ona writes only to Handshake names, so a key (an npub or
// hex) only by the name it has, which must still name it.
func (in *Inbox) findRecipient(ctx context.Context, target string) (recipient, error) {
	key, err := bareKey(target)
	if err != nil {
		return recipient{}, err
	}
	if key != "" {
		in.mu.Lock()
		name := in.state.Contacts[key]
		in.mu.Unlock()
		if name == "" {
			return recipient{}, fmt.Errorf("%s has no Handshake name that Ona knows of, and Ona writes only to names. Write to their address, such as hola@galetaire.", shortKey(key))
		}
		target = name
	}
	res := in.resolveToWrite(ctx, target)
	if !res.OK {
		return recipient{}, fmt.Errorf("%s: %s", strings.TrimSpace(target), lookupProblem(strings.TrimSpace(target), res))
	}
	if key != "" && res.PubKey != key {
		return recipient{}, fmt.Errorf("%s now names another key (%s), not %s, so Ona won't write to it.", res.Address, shortKey(res.PubKey), shortKey(key))
	}
	in.noteLookup(res.PubKey, res)
	r := recipient{label: res.Address, address: res.Address, pubkey: res.PubKey, inbox: res.Inbox, source: "their name's record (DNSSEC)"}
	if len(r.inbox) == 0 {
		// The name gives the key but no inbox: the key's own kind 10050 list
		from := res.Relays
		if len(from) == 0 {
			from = defaultRelays
		}
		r.inbox, r.source = inboxList(ctx, res.PubKey, from), "their kind 10050 list"
	}
	return r, nil
}

// bareKey: an npub or 64 hex characters ("" if target is neither)
func bareKey(target string) (string, error) {
	t := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(target)), "nostr:")
	if hexKeyRE.MatchString(t) {
		return t, nil
	}
	if strings.HasPrefix(t, "npub1") {
		prefix, data, err := nip19.Decode(t)
		if err != nil || prefix != "npub" {
			return "", fmt.Errorf("%q isn't a valid npub", target)
		}
		return data.(string), nil
	}
	return "", nil
}

// inboxList: the relays in a key's kind 10050 list, found on any of relays
func inboxList(ctx context.Context, pubkey string, relays []string) []string {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	results := make(chan *nostr.Event, len(relays))
	for _, r := range relays {
		go func(r string) {
			conn, err := DialRelay(ctx, r)
			if err != nil {
				results <- nil
				return
			}
			defer conn.Close()
			events, _ := conn.Query(ctx, nostr.Filter{Kinds: []int{kindInboxList}, Authors: []string{pubkey}, Limit: 1})
			var best *nostr.Event
			for i := range events {
				if events[i].PubKey == pubkey && (best == nil || events[i].CreatedAt > best.CreatedAt) {
					best = &events[i]
				}
			}
			results <- best
		}(r)
	}
	var newest *nostr.Event
	for range relays {
		if ev := <-results; ev != nil && (newest == nil || ev.CreatedAt > newest.CreatedAt) {
			newest = ev
		}
	}
	out := []string{}
	if newest != nil {
		for _, tag := range newest.Tags {
			if len(tag) >= 2 && tag[0] == "relay" {
				for _, u := range relayList(tag[1]) {
					if !contains(out, u) {
						out = append(out, u)
					}
				}
			}
		}
	}
	return out
}

// Send writes one message to everyone in req.To, plus your own copy, which
// goes straight into this relay's store.
func (in *Inbox) Send(ctx context.Context, req SendRequest) (SendResult, error) {
	in.mu.Lock()
	signer := in.signer
	in.mu.Unlock()
	if signer == nil {
		return SendResult{}, errors.New("connect Clau first")
	}
	me := signer.PublicKey()
	files, err := in.uploadsFor(req.Files)
	if err != nil {
		return SendResult{}, err
	}
	if strings.TrimSpace(req.Text) == "" && len(files) == 0 {
		return SendResult{}, errors.New("the message is empty")
	}
	if err := checkStyle(req.Font, req.FontSize); err != nil {
		return SendResult{}, err
	}
	// To, then Cc, then Bcc: someone in two of them is kept in the first
	fields := []struct{ role, text string }{{"", req.To}, {"cc", req.Cc}, {"bcc", req.Bcc}}
	count := 0
	for _, f := range fields {
		count += len(splitTargets(f.text))
	}
	if count == 0 {
		return SendResult{}, errors.New("who to? Give an address such as hola@galetaire")
	}
	if count > maxRecipients {
		return SendResult{}, fmt.Errorf("that's %d recipients: Ona sends to at most %d at once", count, maxRecipients)
	}
	// Your name and everyone's are looked up at once
	type target struct {
		role, text string
		r          recipient
		err        error
	}
	var targets []target
	for _, f := range fields {
		for _, t := range splitTargets(f.text) {
			targets = append(targets, target{role: f.role, text: t})
		}
	}
	var address string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		address, err = in.ownName(ctx, me)
	}()
	for i := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			targets[i].r, targets[i].err = in.findRecipient(ctx, targets[i].text)
		}()
	}
	wg.Wait()
	if err != nil {
		return SendResult{}, err
	}
	var recipients []recipient
	for _, f := range fields {
		for _, t := range targets {
			if t.role != f.role {
				continue
			}
			r, err := t.r, t.err
			if err != nil {
				return SendResult{}, err
			}
			if len(r.inbox) == 0 {
				return SendResult{}, fmt.Errorf("%s has no inbox relays (no inbox= in its record, and no kind 10050 list found), so there's nowhere to deliver", r.label)
			}
			// You get your own copy anyway
			if r.pubkey != me && !containsRecipient(recipients, r.pubkey) {
				r.role = f.role
				if f.role == "bcc" {
					r.label += " (Bcc)"
				}
				recipients = append(recipients, r)
			}
		}
	}
	if len(recipients) == 0 {
		return SendResult{}, errors.New("that's only you: add someone else")
	}
	// Bcc'd people are left out of the message itself
	var to []Recipient
	var bcc []string
	for _, r := range recipients {
		if r.role == "bcc" {
			bcc = append(bcc, r.pubkey)
		} else {
			to = append(to, Recipient{PubKey: r.pubkey, Relay: r.inbox[0], Cc: r.role == "cc"})
		}
	}
	// The text (kind 14), then a kind 15 per file answering it, so apps
	// that show them apart still keep them together
	subject, at := strings.TrimSpace(req.Subject), nostr.Now()
	// Your address goes in each, so Ona on the other side can name you
	var rumors []nostr.Event
	parent := req.ReplyTo
	if strings.TrimSpace(req.Text) != "" {
		rumor := NewRumor(me, to, req.Text, subject, req.ReplyTo)
		rumor.CreatedAt = at
		rumor.ID = rumor.GetID()
		rumor = withAddress(withStyle(rumor, req.Font, req.FontSize), address)
		rumors, parent = append(rumors, rumor), rumor.ID
	}
	for _, f := range files {
		rumor := withAddress(newFileRumor(me, to, f, subject, parent, at), address)
		if len(rumors) == 0 {
			parent = rumor.ID // the next files answer the first
		}
		rumors = append(rumors, rumor)
	}
	if len(bcc) > 0 {
		// Kept before it's sent, so your copy never shows without it
		in.mu.Lock()
		if in.state.Bcc == nil {
			in.state.Bcc = map[string][]string{}
		}
		for _, rumor := range rumors {
			in.state.Bcc[rumor.ID] = bcc
		}
		if err := in.saveState(); err != nil {
			log.Printf("Keeping who was Bcc'd: %v", err)
		}
		in.mu.Unlock()
	}
	result, err := in.deliver(ctx, signer, recipients, rumors)
	if err != nil {
		return SendResult{}, err
	}
	if result.Delivered && req.Draft != "" {
		// Gone from the list now; blanked on the relays after the answer
		in.forgetDraft(req.Draft)
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), relayWait)
			defer cancel()
			if err := in.DeleteDraft(ctx, req.Draft); err != nil {
				log.Printf("Deleting the draft of a sent message: %v", err)
			}
		}()
	}
	return result, nil
}

// deliver seals and wraps the rumors for each recipient and for you, then
// sends them: your copy straight into home, theirs to their inbox relays.
func (in *Inbox) deliver(ctx context.Context, signer Signer, recipients []recipient, rumors []nostr.Event) (SendResult, error) {
	me := signer.PublicKey()
	result := SendResult{ID: rumors[len(rumors)-1].ID}
	if rumors[0].Kind == kindPrivateMessage || rumors[0].Kind == kindFileMessage {
		result.ID = rumors[0].ID
	}

	// Your copy, here
	self := Delivery{Label: "your copy", PubKey: me, Source: "this relay", Results: []RelayResult{{Relay: "this relay", OK: true}}}
	for _, rumor := range rumors {
		own, err := SealAndWrap(ctx, signer, rumor, me, 0)
		if err != nil {
			return SendResult{}, err
		}
		if err := in.home.Deliver(ctx, &own); err != nil {
			self.Results = []RelayResult{{Relay: "this relay", Message: err.Error()}}
			break
		}
		in.mu.Lock()
		if in.signer == signer {
			in.opened[own.ID] = true
			if !in.keepReaction(rumor) {
				in.messages[rumor.ID] = messageFrom(rumor)
			}
			in.localWraps[rumor.ID] = append(in.localWraps[rumor.ID], own)
			if in.cacheKey != nil {
				in.cache[own.ID], in.cacheDirty = rumor, true
			}
		}
		in.mu.Unlock()
	}

	for _, r := range recipients {
		pow := 0
		for _, bits := range parallel(r.inbox, func(relay string) int {
			if in.isOwnRelay(relay) {
				return 0
			}
			return knownMinPow(ctx, relay)
		}) {
			pow = max(pow, bits)
		}
		if pow > maxPowBits {
			pow = maxPowBits
		}
		var wraps []nostr.Event
		for _, rumor := range rumors {
			wrap, err := SealAndWrap(ctx, signer, rumor, r.pubkey, pow)
			if err != nil {
				return SendResult{}, err
			}
			wraps = append(wraps, wrap)
		}
		d := Delivery{Label: r.label, PubKey: r.pubkey, Source: r.source, Results: make([]RelayResult, len(r.inbox))}
		var wg sync.WaitGroup
		for i, relay := range r.inbox {
			wg.Add(1)
			go func(i int, relay string) {
				defer wg.Done()
				res := RelayResult{Relay: relay, OK: true}
				var err error
				if in.isOwnRelay(relay) {
					for _, w := range wraps {
						if err = in.home.Deliver(ctx, &w); err != nil {
							break
						}
					}
				} else {
					err = publishTo(ctx, relay, signer, wraps...)
				}
				if err != nil {
					res.OK, res.Message = false, err.Error()
				}
				d.Results[i] = res
			}(i, relay)
		}
		wg.Wait()
		for _, res := range d.Results {
			if res.OK {
				result.Delivered = true
			}
		}
		result.Deliveries = append(result.Deliveries, d)
		in.mu.Lock()
		if in.state.Contacts[r.pubkey] != r.address {
			in.state.Contacts[r.pubkey] = r.address
			in.saveState()
		}
		in.noted(r.pubkey)
		in.mu.Unlock()
	}
	result.Deliveries = append([]Delivery{self}, result.Deliveries...)
	if len(recipients) == 0 {
		result.Delivered = self.Results[0].OK // a note to yourself
	}
	return result, nil
}

// ownName: your address, checked now (with DNSSEC): Ona doesn't send from a
// name whose record hasn't the key you sign with. When it can't be checked
// quickly, that doesn't hold your mail up: whoever gets it checks your name
// themselves (naming.go).
func (in *Inbox) ownName(ctx context.Context, me string) (string, error) {
	in.mu.Lock()
	address := in.state.Address
	in.mu.Unlock()
	if address == "" {
		return "", errNoName
	}
	res, ok := in.resolveWithin(ctx, address, quickWait)
	if !ok {
		in.mu.Lock()
		last := in.selfCheck
		in.mu.Unlock()
		// Unless the last check settled that it isn't yours
		if last == nil || (last.OK && last.PubKey == me) {
			return address, nil
		}
		res = *last
	}
	in.mu.Lock()
	if in.state.Address == address {
		in.selfCheck = &res
	}
	in.notePicture(me, res)
	in.mu.Unlock()
	switch {
	case res.OK && res.PubKey == me:
		return res.Address, nil
	case res.OK:
		return "", fmt.Errorf("your address %s now names another key (%s), not the one you sign with, so Ona won't send from it", res.Address, shortKey(res.PubKey))
	}
	return "", fmt.Errorf("your address %s doesn't work now, so Ona won't send from it: %s", address, res.Reason)
}

func containsRecipient(list []recipient, pubkey string) bool {
	for _, r := range list {
		if r.pubkey == pubkey {
			return true
		}
	}
	return false
}

func publishTo(ctx context.Context, url string, signer Signer, events ...nostr.Event) error {
	ctx, cancel := context.WithTimeout(ctx, relayWait*time.Duration(max(1, len(events)/4+1)))
	defer cancel()
	conn, err := DialRelay(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close()
	signedIn := false
	for _, ev := range events {
		err = conn.Publish(ctx, ev)
		// Some relays want a sign-in before any write
		if isAuthRequired(err) && !signedIn {
			if err := conn.SignIn(ctx, signer, 3*time.Second); err != nil {
				return fmt.Errorf("signing in: %w", err)
			}
			signedIn = true
			err = conn.Publish(ctx, ev)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// relayMinPow: the proof of work a relay asks for in its NIP-11 document (0 if none or unknown)
func relayMinPow(ctx context.Context, url string) int {
	bits, _ := fetchMinPow(ctx, url)
	return bits
}

func fetchMinPow(ctx context.Context, url string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := fetchInfo(ctx, url)
	if err != nil || info.Limitation == nil {
		return 0, err
	}
	return info.Limitation.MinPowDifficulty, nil
}

// knownMinPow: relayMinPow, kept for powFor, so sending doesn't wait for
// each relay's document every time; an unreachable relay is asked again
// sooner.
func knownMinPow(ctx context.Context, url string) int {
	powMu.Lock()
	known, ok := powKnown[url]
	powMu.Unlock()
	if ok && time.Now().Before(known.until) {
		return known.bits
	}
	bits, err := fetchMinPow(ctx, url)
	keep := powFor
	if err != nil {
		keep = powFor / 12
	}
	powMu.Lock()
	powKnown[url] = powNote{bits, time.Now().Add(keep)}
	powMu.Unlock()
	return bits
}

const powFor = time.Hour

type powNote struct {
	bits  int
	until time.Time
}

var (
	powMu    sync.Mutex
	powKnown = map[string]powNote{}
)

// parallel: f of each item, all at once, in order.
func parallel[T, R any](items []T, f func(T) R) []R {
	out := make([]R, len(items))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = f(item)
		}()
	}
	wg.Wait()
	return out
}

// addWork adds a NIP-13 nonce to an unsigned event that wrapKey will sign.
func addWork(ctx context.Context, ev *nostr.Event, wrapKey string, bits int) error {
	pk, err := nostr.GetPublicKey(wrapKey)
	if err != nil {
		return err
	}
	ev.PubKey = pk
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	tag, err := nip13.DoWork(ctx, *ev, bits)
	if err != nil {
		return fmt.Errorf("computing proof of work (%d bits): %w", bits, err)
	}
	ev.Tags = append(ev.Tags, tag)
	return nil
}
