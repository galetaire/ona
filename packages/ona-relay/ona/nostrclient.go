package ona

// A small Nostr relay client for the inbox: dial, sign in (NIP-42), publish,
// query until EOSE, and live subscriptions. go-nostr's own client (nostr.Relay)
// reads the sign-in challenge without a lock while its read loop writes it, so
// this one keeps all shared state behind a mutex, and one goroutine reads.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/nbd-wtf/go-nostr"
)

const (
	dialTimeout   = 8 * time.Second
	maxRelayFrame = 4 << 20
)

// RelayError is a relay's refusal ("auth-required: …", "restricted: …").
type RelayError struct{ Reason string }

func (e RelayError) Error() string { return e.Reason }

func isAuthRequired(err error) bool {
	var re RelayError
	return errors.As(err, &re) && strings.HasPrefix(re.Reason, "auth-required:")
}

type okResult struct {
	ok     bool
	reason string
}

// Only the read goroutine closes events (at CLOSED or when the connection
// ends); unsubscribe closes stop, so a pending delivery gives up.
type relaySub struct {
	events chan nostr.Event
	done   chan string // the CLOSED reason, or "" at EOSE (one value)
	stop   chan struct{}
	live   bool
}

type RelayConn struct {
	URL  string
	ws   *websocket.Conn
	wmu  sync.Mutex // writes
	mu   sync.Mutex // everything below
	chal string
	// Closed and replaced each time a challenge arrives
	chalCh chan struct{}
	subs   map[string]*relaySub
	oks    map[string]chan okResult
	seq    int
	closed chan struct{}
	err    error
}

func DialRelay(ctx context.Context, url string) (*RelayConn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	ws, _, err := Net.websocketDialer(url).DialContext(ctx, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	ws.SetReadLimit(maxRelayFrame)
	c := &RelayConn{URL: url, ws: ws, chalCh: make(chan struct{}), subs: map[string]*relaySub{}, oks: map[string]chan okResult{}, closed: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *RelayConn) read() {
	var err error
	defer func() {
		c.mu.Lock()
		c.err = err
		for id, s := range c.subs {
			close(s.events)
			delete(c.subs, id)
		}
		c.mu.Unlock()
		close(c.closed)
	}()
	for {
		var data []byte
		if _, data, err = c.ws.ReadMessage(); err != nil {
			return
		}
		switch env := nostr.ParseMessage(string(data)).(type) {
		case *nostr.AuthEnvelope:
			if env.Challenge != nil {
				c.mu.Lock()
				c.chal = *env.Challenge
				close(c.chalCh)
				c.chalCh = make(chan struct{})
				c.mu.Unlock()
			}
		case *nostr.OKEnvelope:
			c.mu.Lock()
			if ch, ok := c.oks[env.EventID]; ok {
				ch <- okResult{env.OK, env.Reason}
				delete(c.oks, env.EventID)
			}
			c.mu.Unlock()
		case *nostr.EventEnvelope:
			if env.SubscriptionID == nil {
				continue
			}
			c.mu.Lock()
			s := c.subs[*env.SubscriptionID]
			c.mu.Unlock()
			if s == nil {
				continue
			}
			if ok, _ := env.Event.CheckSignature(); !ok || !env.Event.CheckID() {
				continue
			}
			select {
			case s.events <- env.Event:
			case <-s.stop:
			case <-time.After(10 * time.Second):
				// A reader that stopped listening: drop rather than stall the connection
			}
		case *nostr.EOSEEnvelope:
			c.finish(string(*env), "")
		case *nostr.ClosedEnvelope:
			c.finish(env.SubscriptionID, "closed: "+env.Reason)
		}
	}
}

// finish ends a query at EOSE (reason "") or CLOSED; a live subscription
// only ends with CLOSED.
func (c *RelayConn) finish(id, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.subs[id]
	if s == nil || (s.live && reason == "") {
		return
	}
	select {
	case s.done <- strings.TrimPrefix(reason, "closed: "):
	default:
	}
	if reason != "" {
		close(s.events)
		delete(c.subs, id)
	}
}

func (c *RelayConn) send(msg ...any) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.ws.WriteJSON(msg)
}

func (c *RelayConn) Close() {
	c.ws.Close()
	<-c.closed
}

func (c *RelayConn) Done() <-chan struct{} { return c.closed }

// waitOK sends an EVENT or AUTH and waits for the relay's OK.
func (c *RelayConn) waitOK(ctx context.Context, verb string, ev nostr.Event) error {
	ch := make(chan okResult, 1)
	c.mu.Lock()
	c.oks[ev.ID] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.oks, ev.ID)
		c.mu.Unlock()
	}()
	if err := c.send(verb, ev); err != nil {
		return err
	}
	select {
	case r := <-ch:
		if !r.ok {
			return RelayError{r.reason}
		}
		return nil
	case <-c.closed:
		return fmt.Errorf("%s closed the connection", c.URL)
	case <-ctx.Done():
		return fmt.Errorf("%s didn't answer: %w", c.URL, ctx.Err())
	}
}

// Challenged: has the relay sent a NIP-42 challenge yet?
func (c *RelayConn) Challenged() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.chal != ""
}

// SignIn answers the relay's NIP-42 challenge as signer, waiting up to wait
// for one to arrive. A relay that sends none is left alone (nil).
func (c *RelayConn) SignIn(ctx context.Context, signer Signer, wait time.Duration) error {
	c.mu.Lock()
	chal, ch := c.chal, c.chalCh
	c.mu.Unlock()
	if chal == "" {
		select {
		case <-ch:
		case <-time.After(wait):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
		c.mu.Lock()
		chal = c.chal
		c.mu.Unlock()
	}
	ev := nostr.Event{Kind: nostr.KindClientAuthentication, CreatedAt: nostr.Now(), Tags: nostr.Tags{{"relay", c.URL}, {"challenge", chal}}}
	if err := signer.Sign(ctx, &ev); err != nil {
		return err
	}
	return c.waitOK(ctx, "AUTH", ev)
}

func (c *RelayConn) Publish(ctx context.Context, ev nostr.Event) error {
	return c.waitOK(ctx, "EVENT", ev)
}

func (c *RelayConn) subscribe(filter nostr.Filter, live bool) (string, *relaySub, error) {
	c.mu.Lock()
	c.seq++
	id := fmt.Sprintf("ona%d", c.seq)
	s := &relaySub{events: make(chan nostr.Event, 64), done: make(chan string, 1), stop: make(chan struct{}), live: live}
	c.subs[id] = s
	c.mu.Unlock()
	if err := c.send("REQ", id, filter); err != nil {
		c.mu.Lock()
		delete(c.subs, id)
		c.mu.Unlock()
		return "", nil, err
	}
	return id, s, nil
}

func (c *RelayConn) unsubscribe(id string) {
	c.mu.Lock()
	s, open := c.subs[id]
	if open {
		delete(c.subs, id)
		close(s.stop)
	}
	c.mu.Unlock()
	if open {
		c.send("CLOSE", id)
	}
}

// Query returns the stored events matching filter (up to EOSE). A CLOSED
// answer is a RelayError with the relay's reason.
func (c *RelayConn) Query(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	id, s, err := c.subscribe(filter, false)
	if err != nil {
		return nil, err
	}
	defer c.unsubscribe(id)
	var events []nostr.Event
	for {
		select {
		case ev, open := <-s.events:
			if !open {
				// CLOSED (its reason is waiting) or the connection ended
				select {
				case reason := <-s.done:
					return events, RelayError{reason}
				default:
					return events, fmt.Errorf("%s closed the connection", c.URL)
				}
			}
			events = append(events, ev)
		case reason := <-s.done:
			if reason != "" {
				return events, RelayError{reason}
			}
			// EOSE: take what already arrived, then stop
			for {
				select {
				case ev, open := <-s.events:
					if !open {
						return events, nil
					}
					events = append(events, ev)
				default:
					return events, nil
				}
			}
		case <-ctx.Done():
			return events, fmt.Errorf("%s didn't finish answering: %w", c.URL, ctx.Err())
		}
	}
}

// Subscribe delivers matching events, stored and new. The channel closes if
// the relay closes the subscription or the connection ends; when ctx ends the
// subscription stops, and the caller should stop reading too.
func (c *RelayConn) Subscribe(ctx context.Context, filter nostr.Filter) (<-chan nostr.Event, error) {
	id, s, err := c.subscribe(filter, true)
	if err != nil {
		return nil, err
	}
	go func() {
		select {
		case <-ctx.Done():
			c.unsubscribe(id)
		case <-c.closed:
		}
	}()
	return s.events, nil
}
