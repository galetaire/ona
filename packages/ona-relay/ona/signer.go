package ona

// Who the inbox signs and decrypts as. In production that's Clau's remote
// signer (NIP-46 "bunker"): the key stays in Clau, and Ona only holds a
// client key that Clau approved once (with a passkey, when you made the
// bunker:// link) and can revoke. The tests use local keys, and so does
// ONA_NSEC, a test key for running a second identity.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
	"github.com/nbd-wtf/go-nostr/nip44"
)

type Signer interface {
	PublicKey() string
	// Sign fills in the event's pubkey, id and signature
	Sign(ctx context.Context, ev *nostr.Event) error
	// NIP-44 with peer
	Encrypt(ctx context.Context, peer, text string) (string, error)
	Decrypt(ctx context.Context, peer, payload string) (string, error)
}

// ---------- a local key ----------

type localSigner struct{ sk, pk string }

func newLocalSigner(sk string) (*localSigner, error) {
	pk, err := nostr.GetPublicKey(sk)
	if err != nil {
		return nil, err
	}
	return &localSigner{sk, pk}, nil
}

// TestKeySigner: a signer for ONA_NSEC, a test key given as nsec or 64 hex.
// The errors never repeat the value.
func TestKeySigner(value string) (Signer, error) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "npub") {
		return nil, errors.New("ONA_NSEC holds an npub: it needs the secret key (nsec)")
	}
	if strings.HasPrefix(value, "nsec") {
		prefix, data, err := nip19.Decode(value)
		if err != nil || prefix != "nsec" {
			return nil, errors.New("ONA_NSEC isn't a valid nsec")
		}
		value = data.(string)
	}
	value = strings.ToLower(value)
	if !hexKeyRE.MatchString(value) {
		return nil, errors.New("ONA_NSEC must be an nsec or 64 hex characters")
	}
	signer, err := newLocalSigner(value)
	if err != nil {
		return nil, errors.New("ONA_NSEC isn't a usable key")
	}
	return signer, nil
}

func (l *localSigner) PublicKey() string { return l.pk }

func (l *localSigner) Sign(_ context.Context, ev *nostr.Event) error { return ev.Sign(l.sk) }

func (l *localSigner) Encrypt(_ context.Context, peer, text string) (string, error) {
	key, err := nip44.GenerateConversationKey(peer, l.sk)
	if err != nil {
		return "", err
	}
	return nip44.Encrypt(text, key)
}

func (l *localSigner) Decrypt(_ context.Context, peer, payload string) (string, error) {
	key, err := nip44.GenerateConversationKey(peer, l.sk)
	if err != nil {
		return "", err
	}
	return nip44.Decrypt(payload, key)
}

// ---------- NIP-46 ----------

const (
	bunkerCallTimeout = 45 * time.Second
	// Connecting may wait for an approval in Clau
	bunkerConnectTimeout = 3 * time.Minute
)

type BunkerLink struct {
	Remote string
	Relays []string
	Secret string
}

// ParseBunkerLink reads bunker://<remote pubkey>?relay=wss://…&secret=…
func ParseBunkerLink(link string) (BunkerLink, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "bunker" {
		return BunkerLink{}, errors.New("that isn't a bunker:// link: make one on Clau's Nostr page")
	}
	remote := strings.ToLower(u.Host)
	if !hexKeyRE.MatchString(remote) {
		return BunkerLink{}, errors.New("the bunker:// link doesn't start with a public key")
	}
	var relays []string
	for _, r := range u.Query()["relay"] {
		for _, clean := range relayList(r) {
			if !contains(relays, clean) {
				relays = append(relays, clean)
			}
		}
	}
	if len(relays) == 0 {
		return BunkerLink{}, errors.New("the bunker:// link names no relay")
	}
	return BunkerLink{Remote: remote, Relays: relays, Secret: u.Query().Get("secret")}, nil
}

type bunkerResponse struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	Error  string `json:"error"`
}

// Bunker talks to a remote signer over its relays. It keeps a connection to
// each relay (reconnecting as needed) and listens for answers addressed to
// its client key.
type Bunker struct {
	clientSK, clientPK, remote string
	relays                     []string
	convKey                    [32]byte
	onAuth                     func(url string)
	prefix                     string
	seq                        atomic.Uint64
	// The signer answered that it doesn't know this app (any more): Clau
	// forgets its apps when its key is entered again or the app is removed
	forgotten atomic.Bool

	mu      sync.Mutex
	conns   map[string]*RelayConn
	ready   chan struct{} // closed once any relay is connected
	pending map[string]chan bunkerResponse
	// The requests still waiting, sent to each relay once, those that
	// connect after them too: the first relay up may be one the signer
	// doesn't hear on (Clau, through relay.primal.net), and connecting is
	// the first request
	outbox map[string]*outgoing

	ctx    context.Context
	cancel context.CancelFunc
}

func NewBunker(clientSK, remote string, relays []string, onAuth func(string)) (*Bunker, error) {
	clientPK, err := nostr.GetPublicKey(clientSK)
	if err != nil {
		return nil, err
	}
	key, err := nip44.GenerateConversationKey(remote, clientSK)
	if err != nil {
		return nil, err
	}
	// Each relay once: a request counts every relay's answer
	seen := map[string]bool{}
	relays = slices.DeleteFunc(slices.Clone(relays), func(r string) bool {
		if seen[r] {
			return true
		}
		seen[r] = true
		return false
	})
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bunker{clientSK: clientSK, clientPK: clientPK, remote: remote, relays: relays, convKey: key, onAuth: onAuth,
		prefix: "ona-" + strconv.Itoa(rand.IntN(1<<20)), conns: map[string]*RelayConn{}, ready: make(chan struct{}),
		pending: map[string]chan bunkerResponse{}, outbox: map[string]*outgoing{}, ctx: ctx, cancel: cancel}
	for _, r := range relays {
		go b.keep(r)
	}
	return b, nil
}

func (b *Bunker) Close() { b.cancel() }

// keep stays connected to one relay, listening for answers.
func (b *Bunker) keep(relay string) {
	backoff := time.Second
	said := ""
	for b.ctx.Err() == nil {
		conn, err := DialRelay(b.ctx, relay)
		if err != nil && b.ctx.Err() == nil && err.Error() != said {
			// Once per new reason: the signer's relay out of reach is why
			// connecting waits
			said = err.Error()
			log.Printf("The signer's relay %s: %v", relay, err)
		}
		if err == nil {
			since := nostr.Now() - 10
			var events <-chan nostr.Event
			events, err = conn.Subscribe(b.ctx, nostr.Filter{Kinds: []int{nostr.KindNostrConnect}, Tags: nostr.TagMap{"p": {b.clientPK}}, Since: &since})
			if err == nil {
				b.mu.Lock()
				b.conns[relay] = conn
				select {
				case <-b.ready:
				default:
					close(b.ready)
				}
				for _, o := range b.outbox {
					b.sendLocked(b.ctx, o, relay, conn)
				}
				b.mu.Unlock()
				backoff = time.Second
				b.listen(events)
				b.mu.Lock()
				delete(b.conns, relay)
				b.mu.Unlock()
			}
			conn.Close()
		}
		select {
		case <-b.ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (b *Bunker) listen(events <-chan nostr.Event) {
	for {
		select {
		case <-b.ctx.Done():
			return
		case ev, open := <-events:
			if !open {
				return
			}
			if ev.PubKey != b.remote {
				continue
			}
			plain, err := nip44.Decrypt(ev.Content, b.convKey)
			if err != nil {
				continue
			}
			var resp bunkerResponse
			if json.Unmarshal([]byte(plain), &resp) != nil {
				continue
			}
			b.mu.Lock()
			ch := b.pending[resp.ID]
			b.mu.Unlock()
			if ch == nil {
				continue
			}
			// The signer wants this approved first: show where, keep waiting
			if resp.Result == "auth_url" {
				if b.onAuth != nil {
					b.onAuth(resp.Error)
				}
				continue
			}
			select {
			case ch <- resp:
			default:
			}
		}
	}
}

// outgoing: a request on its way, and the relays it went to
type outgoing struct {
	ev      nostr.Event
	sent    map[string]bool
	results chan error // each relay's answer to it
}

// sendLocked sends o to relay once (b.mu held).
func (b *Bunker) sendLocked(ctx context.Context, o *outgoing, relay string, conn *RelayConn) {
	if o.sent[relay] {
		return
	}
	o.sent[relay] = true
	go func() {
		err := conn.Publish(ctx, o.ev)
		select {
		case o.results <- err:
		default:
		}
	}()
}

// Call sends one request and waits for its answer.
func (b *Bunker) Call(ctx context.Context, method string, params ...string) (string, error) {
	if params == nil {
		params = []string{}
	}
	id := fmt.Sprintf("%s-%d", b.prefix, b.seq.Add(1))
	body, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	content, err := nip44.Encrypt(string(body), b.convKey)
	if err != nil {
		return "", err
	}
	ev := nostr.Event{Kind: nostr.KindNostrConnect, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"p", b.remote}}, Content: content}
	if err := ev.Sign(b.clientSK); err != nil {
		return "", err
	}
	ch := make(chan bunkerResponse, 1)
	o := &outgoing{ev: ev, sent: map[string]bool{}, results: make(chan error, len(b.relays))}
	b.mu.Lock()
	b.pending[id] = ch
	b.outbox[id] = o
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.pending, id)
		delete(b.outbox, id)
		b.mu.Unlock()
	}()

	select {
	case <-b.ready:
	case <-ctx.Done():
		return "", fmt.Errorf("couldn't reach the signer's relays (%s)", strings.Join(b.relays, ", "))
	}
	b.mu.Lock()
	for relay, c := range b.conns {
		b.sendLocked(ctx, o, relay, c)
	}
	b.mu.Unlock()

	// If every one of the signer's relays turns the request down
	// (rate-limited, say), no answer can come: say why now rather than when
	// the wait runs out
	var refused []string
	for {
		select {
		case resp := <-ch:
			if resp.Error != "" {
				if notConnected(resp.Error) {
					b.forgotten.Store(true)
				}
				return "", fmt.Errorf("the signer says: %s", resp.Error)
			}
			if method != "ping" {
				b.forgotten.Store(false)
			}
			return resp.Result, nil
		case err := <-o.results:
			var no RelayError
			if errors.As(err, &no) {
				refused = append(refused, err.Error())
				if len(refused) >= cap(o.results) {
					return "", fmt.Errorf("the signer's relays didn't pass on the request: %s", strings.Join(refused, "; "))
				}
			}
		case <-ctx.Done():
			return "", fmt.Errorf("the signer didn't answer %s in time", method)
		}
	}
}

// notConnected: does the signer's error say it doesn't know this app? Clau
// says "This app isn’t connected to Clau. Connect it again with a new link."
var notConnectedRe = regexp.MustCompile(`(?i)\b(isn['’]?t|not|no longer) connected\b|\bunknown (app|client)\b`)

func notConnected(msg string) bool { return notConnectedRe.MatchString(msg) }

// Forgotten: has the signer said it doesn't know this app any more?
func (b *Bunker) Forgotten() bool { return b.forgotten.Load() }

// BunkerSigner is a Signer backed by a Bunker, for one user key.
type BunkerSigner struct {
	bunker *Bunker
	user   string
}

func (s *BunkerSigner) PublicKey() string { return s.user }

// Forgotten: Clau (or another signer) no longer knows Ona: connect it again.
func (s *BunkerSigner) Forgotten() bool { return s.bunker.Forgotten() }

func callCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, has := ctx.Deadline(); has {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, bunkerCallTimeout)
}

func (s *BunkerSigner) Sign(ctx context.Context, ev *nostr.Event) error {
	ctx, cancel := callCtx(ctx)
	defer cancel()
	template, _ := json.Marshal(map[string]any{"kind": ev.Kind, "content": ev.Content, "tags": ev.Tags, "created_at": ev.CreatedAt})
	result, err := s.bunker.Call(ctx, "sign_event", string(template))
	if err != nil {
		return err
	}
	var signed nostr.Event
	if err := json.Unmarshal([]byte(result), &signed); err != nil {
		return errors.New("the signer sent back something that isn't an event")
	}
	// Check it's what we asked for, signed by the right key
	if signed.PubKey != s.user || signed.Kind != ev.Kind || signed.Content != ev.Content || signed.CreatedAt != ev.CreatedAt || !signed.CheckID() {
		return errors.New("the signer signed something other than what was asked")
	}
	if ok, _ := signed.CheckSignature(); !ok {
		return errors.New("the signer's signature is invalid")
	}
	*ev = signed
	return nil
}

func (s *BunkerSigner) Encrypt(ctx context.Context, peer, text string) (string, error) {
	ctx, cancel := callCtx(ctx)
	defer cancel()
	return s.bunker.Call(ctx, "nip44_encrypt", peer, text)
}

func (s *BunkerSigner) Decrypt(ctx context.Context, peer, payload string) (string, error) {
	ctx, cancel := callCtx(ctx)
	defer cancel()
	return s.bunker.Call(ctx, "nip44_decrypt", peer, payload)
}

func (s *BunkerSigner) Close() { s.bunker.Close() }

// ---------- the saved session ----------

// signerSession is what Ona keeps in <data>/signer.json to reconnect after
// a restart. The client key only lets Ona ask Clau; Clau can revoke it.
type signerSession struct {
	Client string `json:"client"`
	Bunker struct {
		PubKey string   `json:"pubkey"`
		Relays []string `json:"relays"`
	} `json:"bunker"`
	User string `json:"user"`
}

func sessionPath(dataDir string) string { return filepath.Join(dataDir, "signer.json") }

// ConnectBunker uses a bunker:// link (single use), finds the user's key and
// saves the session. onAuth gets an approval URL if the signer asks for one.
func ConnectBunker(ctx context.Context, dataDir, link string, onAuth func(string)) (*BunkerSigner, error) {
	parsed, err := ParseBunkerLink(link)
	if err != nil {
		return nil, err
	}
	clientSK := nostr.GeneratePrivateKey()
	b, err := NewBunker(clientSK, parsed.Remote, parsed.Relays, onAuth)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, bunkerConnectTimeout)
	defer cancel()
	if _, err := b.Call(ctx, "connect", parsed.Remote, parsed.Secret); err != nil {
		b.Close()
		return nil, err
	}
	user, err := b.Call(ctx, "get_public_key")
	if err != nil {
		b.Close()
		return nil, err
	}
	user = strings.ToLower(strings.TrimSpace(user))
	if !hexKeyRE.MatchString(user) {
		b.Close()
		return nil, fmt.Errorf("the signer gave %q as your public key", user)
	}
	var session signerSession
	session.Client, session.Bunker.PubKey, session.Bunker.Relays, session.User = clientSK, parsed.Remote, parsed.Relays, user
	if err := writeJSONFile(sessionPath(dataDir), session); err != nil {
		b.Close()
		return nil, err
	}
	return &BunkerSigner{bunker: b, user: user}, nil
}

// SavedBunker reconnects with the saved session; nil if there's none.
func SavedBunker(dataDir string, onAuth func(string)) (*BunkerSigner, error) {
	data, err := os.ReadFile(sessionPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var session signerSession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("signer.json: %w", err)
	}
	b, err := NewBunker(session.Client, session.Bunker.PubKey, session.Bunker.Relays, onAuth)
	if err != nil {
		return nil, fmt.Errorf("signer.json: %w", err)
	}
	return &BunkerSigner{bunker: b, user: session.User}, nil
}

func ForgetBunker(dataDir string) error {
	err := os.Remove(sessionPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// writeJSONFile writes atomically (a temporary file, then rename), readable
// only by the owner.
func writeJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
