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

// connection: the open connection, or a new one. It signs in only once the
// relay asks (do): public relays never do, and waiting for a challenge that
// never comes cost every new connection three seconds.
func (h *RelayHome) connection(ctx context.Context, fresh bool) (*RelayConn, Signer, error) {
	signer := h.signer()
	if signer == nil {
		return nil, nil, errNoSigner
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.conn; c != nil {
		select {
		case <-c.Done():
		default:
			if !fresh && h.as == signer.PublicKey() {
				return c, signer, nil
			}
		}
		c.Close()
		h.conn = nil
	}
	c, err := DialRelay(ctx, h.URL)
	if err != nil {
		return nil, nil, err
	}
	h.conn, h.as = c, signer.PublicKey()
	return c, signer, nil
}

// do runs f on the connection: signed in first if the relay asks for it,
// and once more on a new connection if the old one had failed.
func (h *RelayHome) do(ctx context.Context, f func(*RelayConn) error) error {
	ctx, cancel := context.WithTimeout(ctx, relayWait)
	defer cancel()
	// try says whether a new connection is worth a second go
	try := func(fresh bool) (bool, error) {
		c, signer, err := h.connection(ctx, fresh)
		if err != nil {
			return false, err
		}
		err = f(c)
		if isAuthRequired(err) {
			// The relay sent its challenge on connect, so it's here by now
			if err := c.SignIn(ctx, signer, 3*time.Second); err != nil {
				return false, err
			}
			err = f(c)
		}
		var refused RelayError
		// The relay said no: asking again won't change that
		return err != nil && !errors.As(err, &refused), err
	}
	again, err := try(false)
	if !again || ctx.Err() != nil {
		return err
	}
	_, err = try(true)
	return err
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
