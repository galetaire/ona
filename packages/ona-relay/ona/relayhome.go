package ona

// Your relay reached over the network, as the inbox's home for an app that
// isn't on the relay's machine, such as Ona on your phone. One connection,
// signed in as you, is kept open: each sign-in is a signature, and with
// Clau a signature is a request to it.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

type RelayHome struct {
	URL    string
	signer func() Signer

	mu   sync.Mutex
	conn *RelayConn
	as   string // the key conn is signed in as
}

// NewRelayHome: the relay at url, signed in as whoever signer returns (the
// inbox's signer: Inbox.Signer).
func NewRelayHome(url string, signer func() Signer) *RelayHome {
	return &RelayHome{URL: url, signer: signer}
}

var errNoSigner = errors.New("connect Clau first")

// connection: the open connection, or a new one, signed in.
func (h *RelayHome) connection(ctx context.Context, fresh bool) (*RelayConn, error) {
	signer := h.signer()
	if signer == nil {
		return nil, errNoSigner
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.conn; c != nil {
		select {
		case <-c.Done():
		default:
			if !fresh && h.as == signer.PublicKey() {
				return c, nil
			}
		}
		c.Close()
		h.conn = nil
	}
	c, err := DialRelay(ctx, h.URL)
	if err != nil {
		return nil, err
	}
	if err := c.SignIn(ctx, signer, 3*time.Second); err != nil {
		c.Close()
		return nil, err
	}
	h.conn, h.as = c, signer.PublicKey()
	return c, nil
}

// do runs f on the connection, once more on a new one if the old one failed.
func (h *RelayHome) do(ctx context.Context, f func(*RelayConn) error) error {
	ctx, cancel := context.WithTimeout(ctx, relayWait)
	defer cancel()
	c, err := h.connection(ctx, false)
	if err != nil {
		return err
	}
	if err = f(c); err == nil {
		return nil
	}
	var refused RelayError
	if errors.As(err, &refused) && !isAuthRequired(err) {
		return err // the relay said no: asking again won't change that
	}
	if c, err = h.connection(ctx, true); err != nil {
		return err
	}
	return f(c)
}

func (h *RelayHome) QueryEvents(ctx context.Context, filter nostr.Filter) (chan *nostr.Event, error) {
	var events []nostr.Event
	err := h.do(ctx, func(c *RelayConn) error {
		var err error
		events, err = c.Query(ctx, filter)
		return err
	})
	if err != nil {
		return nil, err
	}
	ch := make(chan *nostr.Event, len(events))
	for i := range events {
		ch <- &events[i]
	}
	close(ch)
	return ch, nil
}

func (h *RelayHome) ReplaceEvent(ctx context.Context, ev *nostr.Event) error {
	return h.do(ctx, func(c *RelayConn) error { return c.Publish(ctx, *ev) })
}

// DeleteEvent does nothing: a gift wrap is signed by a one-time key, so no
// one can ask a relay to delete it. The relay's own Ona deletes its copy
// when the message's "deleted" mark reaches it (state.go).
func (h *RelayHome) DeleteEvent(ctx context.Context, ev *nostr.Event) error { return nil }

func (h *RelayHome) Deliver(ctx context.Context, wrap *nostr.Event) error {
	return h.ReplaceEvent(ctx, wrap)
}

// IsOwner: the relay keeps mail for you (that's why it's your home).
func (h *RelayHome) IsOwner(pubkey string) bool {
	s := h.signer()
	return s != nil && s.PublicKey() == pubkey
}

func (h *RelayHome) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conn != nil {
		h.conn.Close()
		h.conn = nil
	}
}
