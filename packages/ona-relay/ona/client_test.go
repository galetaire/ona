package ona

// A small Nostr client for the tests. go-nostr's own client (nostr.Relay)
// reads the sign-in challenge without a lock while its read loop writes it,
// so `go test -race` flagged the tests for a race inside that library rather
// than in the relay. This one is just enough: one reader goroutine handing
// parsed messages to the test over a channel, and writes from the test only.

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/nbd-wtf/go-nostr"

	"github.com/galetaire/ones/packages/ona-relay/relay"
)

type client struct {
	t    *testing.T
	url  string
	conn *websocket.Conn
	// The latest sign-in challenge (buffered, newest wins)
	challenge chan string
	// Every other message from the relay, in order
	in   chan nostr.Envelope
	subs int
}

func dial(t *testing.T, url string) *client {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, url: url, conn: conn, challenge: make(chan string, 1), in: make(chan nostr.Envelope, 100)}
	t.Cleanup(func() { conn.Close() })
	go func() {
		defer close(c.in)
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			switch env := nostr.ParseMessage(string(data)).(type) {
			case nil:
			case *nostr.AuthEnvelope:
				if env.Challenge != nil {
					select {
					case <-c.challenge:
					default:
					}
					c.challenge <- *env.Challenge
				}
			default:
				c.in <- env
			}
		}
	}()
	return c
}

func (c *client) send(msg ...any) {
	c.t.Helper()
	if err := c.conn.WriteJSON(msg); err != nil {
		c.t.Fatal(err)
	}
}

// next returns the next message match accepts, skipping the rest.
func (c *client) next(timeout time.Duration, match func(nostr.Envelope) bool) (nostr.Envelope, bool) {
	deadline := time.After(timeout)
	for {
		select {
		case env, open := <-c.in:
			if !open {
				return nil, false
			}
			if match(env) {
				return env, true
			}
		case <-deadline:
			return nil, false
		}
	}
}

// ok waits for the relay's OK on event id: nil if accepted, else its reason.
func (c *client) ok(id string) error {
	c.t.Helper()
	env, found := c.next(3*time.Second, func(e nostr.Envelope) bool {
		ok, is := e.(*nostr.OKEnvelope)
		return is && ok.EventID == id
	})
	if !found {
		c.t.Fatalf("no OK for %s", id)
	}
	if ok := env.(*nostr.OKEnvelope); !ok.OK {
		return errors.New(ok.Reason)
	}
	return nil
}

// signIn answers the relay's NIP-42 challenge as k.
func (c *client) signIn(k key) {
	c.t.Helper()
	var challenge string
	select {
	case challenge = <-c.challenge:
	case <-time.After(3 * time.Second):
		c.t.Fatal("the relay sent no sign-in challenge")
	}
	ev := signed(c.t, k, nostr.Event{Kind: nostr.KindClientAuthentication,
		Tags: nostr.Tags{{"relay", c.url}, {"challenge", challenge}}})
	c.send("AUTH", ev)
	if err := c.ok(ev.ID); err != nil {
		c.t.Fatalf("sign-in refused: %v", err)
	}
}

func (c *client) publish(ev nostr.Event) error {
	c.t.Helper()
	c.send("EVENT", ev)
	return c.ok(ev.ID)
}

func (c *client) subscribe(filter nostr.Filter) string {
	c.t.Helper()
	c.subs++
	id := fmt.Sprintf("sub%d", c.subs)
	c.send("REQ", id, filter)
	return id
}

// query returns the stored events a REQ gets, or the reason it was CLOSED.
func (c *client) query(filter nostr.Filter) ([]nostr.Event, string) {
	c.t.Helper()
	id := c.subscribe(filter)
	var events []nostr.Event
	for {
		env, found := c.next(3*time.Second, func(nostr.Envelope) bool { return true })
		if !found {
			c.t.Fatal("no EOSE or CLOSED")
		}
		switch e := env.(type) {
		case *nostr.EventEnvelope:
			if e.SubscriptionID != nil && *e.SubscriptionID == id {
				events = append(events, e.Event)
			}
		case *nostr.EOSEEnvelope:
			if string(*e) == id {
				c.send("CLOSE", id)
				return events, ""
			}
		case *nostr.ClosedEnvelope:
			if e.SubscriptionID == id {
				return events, e.Reason
			}
		}
	}
}

// event waits up to timeout for an event on subscription id.
func (c *client) event(id string, timeout time.Duration) (nostr.Event, bool) {
	env, found := c.next(timeout, func(e nostr.Envelope) bool {
		ev, is := e.(*nostr.EventEnvelope)
		return is && ev.SubscriptionID != nil && *ev.SubscriptionID == id
	})
	if !found {
		return nostr.Event{}, false
	}
	return env.(*nostr.EventEnvelope).Event, true
}

type key struct{ sk, pk string }

func newKey() key {
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	return key{sk, pk}
}

func signed(t *testing.T, k key, ev nostr.Event) nostr.Event {
	t.Helper()
	if ev.CreatedAt == 0 {
		ev.CreatedAt = nostr.Now()
	}
	if err := ev.Sign(k.sk); err != nil {
		t.Fatal(err)
	}
	return ev
}

// connect opens a client, signed in as `as` unless it's nil.
func connect(t *testing.T, url string, as *key) *client {
	t.Helper()
	c := dial(t, url)
	if as != nil {
		c.signIn(*as)
	}
	return c
}

// The p tags of an event, in order
func pTags(event *nostr.Event) []string {
	var ps []string
	for _, tag := range event.Tags {
		if len(tag) >= 2 && tag[0] == "p" {
			ps = append(ps, tag[1])
		}
	}
	return ps
}

// startRelay: an Ona relay for these owners, with nothing else
func startRelay(t *testing.T, owners ...string) string {
	t.Helper()
	r := relay.Build("", relay.NewRules(owners, 0), nil)
	relay.AttachStore(r, relay.NewMemoryStore())
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// A gift wrap for reader, signed by a fresh random key as NIP-59 does. The
// relay never decrypts, so the content is only a stand-in.
func wrapFor(t *testing.T, reader string) nostr.Event {
	return signed(t, newKey(), nostr.Event{Kind: KindGiftWrap, Tags: nostr.Tags{{"p", reader}}, Content: "sealed",
		CreatedAt: nostr.Now() - 3600})
}
