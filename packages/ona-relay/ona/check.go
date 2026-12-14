package ona

// The address check (Settings): the whole path a message takes to you,
// tested one step at a time, as a mail tester does. Clau, the owner key,
// your _nostr record (with DNSSEC), the inbox relays it lists, and this
// relay at its public address. That last step asks the relay, by its public
// name, for a one-time token only this Ona knows, so an answer proves the
// address really reaches this relay (and the files it serves).
//
// Ona on a phone runs CheckPhone: the same path without the steps only the
// Umbrel has (Clau as the signer, owning this relay, reaching it from
// outside), and with every inbox relay signed in to, your own included.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nbd-wtf/go-nostr/nip19"
)

const (
	checkWait = 15 * time.Second
	probePath = "/.well-known/ona-check/"
)

type CheckStep struct {
	Title  string `json:"title"`
	Status string `json:"status"` // ok, warn or fail
	Detail string `json:"detail"`
}

type CheckReport struct {
	Steps []CheckStep `json:"steps"`
	// No step failed
	OK bool `json:"ok"`
}

// The tokens a running check is waiting for (shared by the relay's handler)
var probes sync.Map

// ServeProbe answers GET /.well-known/ona-check/<token> on the relay, for a
// token a check of this Ona is waiting for.
func ServeProbe(w http.ResponseWriter, r *http.Request) bool {
	token, ok := strings.CutPrefix(r.URL.Path, probePath)
	if !ok || r.Method != http.MethodGet {
		return false
	}
	if _, waiting := probes.Load(token); !waiting {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ona-check " + token))
	return true
}

// Check runs every step, on the Umbrel; steps that need an earlier one are
// skipped when it fails.
func (in *Inbox) Check(ctx context.Context) CheckReport { return in.check(ctx, "") }

// CheckPhone runs the steps that apply to Ona on a phone: the key, your
// address and each inbox relay it lists. signedWith says how the app signs,
// such as "Amber" or "your secret key, kept on this phone".
func (in *Inbox) CheckPhone(ctx context.Context, signedWith string) CheckReport {
	if signedWith == "" {
		signedWith = "this app"
	}
	return in.check(ctx, signedWith)
}

// check: phone is how a phone signs, "" on the Umbrel.
func (in *Inbox) check(ctx context.Context, phone string) (rep CheckReport) {
	add := func(status, title, detail string) {
		rep.Steps = append(rep.Steps, CheckStep{Title: title, Status: status, Detail: detail})
	}
	defer func() {
		rep.OK = true
		for _, s := range rep.Steps {
			if s.Status == "fail" {
				rep.OK = false
			}
		}
	}()

	in.mu.Lock()
	signer, testKey, address := in.signer, in.testKey, in.state.Address
	in.mu.Unlock()
	// How the rest says who signs, and which relay is "ours"
	signs, ours := "Clau", "this relay"
	if phone != "" {
		signs, ours = "Ona", "your relay"
	}
	// The relay from outside: only the Umbrel serves the token it asks for
	ownRelay := func(ownListed *bool) {
		if phone == "" {
			in.checkOwnRelay(ctx, add, ownListed)
		}
	}
	switch {
	case signer == nil && phone != "":
		add("fail", "Signing", "Ona can't sign yet: use your secret key or Amber (in Settings), or Clau (in the inbox).")
		return rep
	case signer == nil:
		add("fail", "Clau", "Ona isn't connected to Clau: connect it in the inbox first.")
		return rep
	}
	me := signer.PublicKey()
	npub, _ := nip19.EncodePublicKey(me)
	// On the Umbrel, your secret key kept here rather than Clau
	_, viaClau := signer.(*BunkerSigner)
	ownKey := phone == "" && !testKey && !viaClau
	if ownKey {
		signs = "Ona"
	}
	switch {
	case testKey:
		add("warn", "Signing key", fmt.Sprintf("Signing as %s with the test key in ONA_NSEC, not Clau.", npub))
	case signerForgotten(signer):
		add("fail", "Clau", "Clau no longer knows Ona (its key was entered again, or Ona was removed from its apps), so nothing opens or sends: in the inbox, choose Connect Clau again and paste a new bunker link.")
	case phone != "":
		add("ok", "Signing", fmt.Sprintf("Ona signs as %s with %s.", npub, phone))
	case ownKey:
		add("ok", "Signing", fmt.Sprintf("Ona signs as %s with your secret key, kept on this Umbrel.", npub))
	default:
		add("ok", "Clau", fmt.Sprintf("Connected; Clau signs as %s.", npub))
	}

	if phone == "" {
		if in.home.IsOwner(me) {
			add("ok", "Owner key", "This relay keeps mail sent to your key.")
		} else {
			add("fail", "Owner key", fmt.Sprintf("Your key isn't an owner of this relay, so it refuses mail to you: add %s under Owner keys.", npub))
		}
	}

	// Your record
	if address == "" {
		add("fail", "Your address", "No address yet: add yours (such as hola@galetaire) in the inbox.")
		ownRelay(nil)
		return rep
	}
	res := in.resolve(ctx, address)
	switch {
	case !res.OK:
		add("fail", "Your address", fmt.Sprintf("%s: %s", address, res.Reason))
		ownRelay(nil)
		return rep
	case res.PubKey != me:
		add("fail", "Your address", fmt.Sprintf("%s's record (at %s) names another key (%s), not the one %s signs with.", res.Address, res.Owner, shortKey(res.PubKey), signs))
		ownRelay(nil)
		return rep
	}
	add("ok", "Your address", fmt.Sprintf("%s's record (at %s) is signed (DNSSEC) and names your key.", res.Address, res.Owner))
	in.noteLookup(res.PubKey, res)

	// Your picture, if the record gives one (pic=)
	if res.Picture != "" {
		if data, err := downloadPicture(ctx, res.Picture); err != nil {
			add("fail", "Your picture", fmt.Sprintf("The record's picture (%s) can't be shown: %v.", res.Picture, err))
		} else {
			detail := fmt.Sprintf("The record's picture loads: a %s of %d KB", strings.TrimPrefix(pictureType(data), "image/"), (len(data)+1023)/1024)
			if pictureHash(res.Picture) != "" {
				detail += ", matching the sha256 its address ends with"
			}
			add("ok", "Your picture", detail+". People who know you see it next to your name.")
		}
	}

	// Where senders deliver
	var public []string
	ownListed := false
	for _, r := range res.Inbox {
		if in.isOwnRelay(r) {
			ownListed = true
		} else {
			public = append(public, r)
		}
	}
	switch {
	case len(res.Inbox) == 0:
		add("fail", "Inbox relays", fmt.Sprintf("The record has no inbox= list, so senders don't know where to deliver. Add one, such as inbox=%s,wss://nos.lol.", orPlaceholder(in.ownURL)))
	case in.ownURL != "" && !ownListed:
		add("warn", "Inbox relays", fmt.Sprintf("Senders deliver to %s, but not to %s (%s): add it to the record's inbox= list.", strings.Join(res.Inbox, ", "), ours, in.ownURL))
	case len(public) == 0:
		add("warn", "Inbox relays", fmt.Sprintf("Only %s is listed. Most Nostr apps can't resolve Handshake names, so add a public relay too, such as wss://nos.lol.", ours))
	default:
		add("ok", "Inbox relays", "Senders deliver to "+strings.Join(res.Inbox, ", ")+".")
	}

	// Each other inbox relay: reachable, and it lets you in to read. A phone
	// reaches your relay over the network like the others, so it's one of them.
	relays := public
	if phone != "" {
		relays = res.Inbox
	}
	steps := make([]CheckStep, len(relays))
	var wg sync.WaitGroup
	for i, r := range relays {
		wg.Add(1)
		go func(i int, r string) {
			defer wg.Done()
			steps[i] = in.checkRelay(ctx, r, signer)
		}(i, r)
	}
	wg.Wait()
	rep.Steps = append(rep.Steps, steps...)

	ownRelay(&ownListed)
	return rep
}

func orPlaceholder(u string) string {
	if u == "" {
		return "wss://ona.<your name>"
	}
	return u
}

// checkRelay signs in to an inbox relay and reads all your mail there, as
// the inbox does, saying how much it keeps and whether any it had is gone
// (relaykeep.go).
func (in *Inbox) checkRelay(ctx context.Context, relay string, signer Signer) CheckStep {
	step := CheckStep{Title: relay}
	ctx, cancel := context.WithTimeout(ctx, keepWait)
	defer cancel()
	k, err := in.keeps(ctx, relay, signer)
	if err != nil {
		step.Status, step.Detail = "fail", fmt.Sprintf("Couldn't read your mail there: %v.", err)
		return step
	}
	// Mail kept there for you shows it takes mail from others; none yet
	// proves nothing either way
	step.Status, step.Detail = "ok", "Reachable; you signed in and read your mail there."
	if k.Count == 0 && len(k.Gone) == 0 {
		step.Detail = "Reachable; you signed in, but it has no mail for you yet, so whether it takes mail from others isn't known."
	} else {
		step.Detail += " " + keepsDetail(k, time.Now())
	}
	if len(k.Gone) > 0 {
		step.Status = "warn"
	}
	if pow := relayMinPow(ctx, relay); pow > 0 {
		step.Detail += fmt.Sprintf(" It asks senders for %d bits of proof of work.", pow)
	}
	return step
}

// checkOwnRelay reaches this relay by its public address and asks it for a
// one-time token. ownListed is nil when the record couldn't be read.
func (in *Inbox) checkOwnRelay(ctx context.Context, add func(status, title, detail string), ownListed *bool) {
	const title = "This relay from outside"
	in.mu.Lock()
	public := in.uploadRemote && len(in.uploadTo) > 0
	in.mu.Unlock()
	if in.ownURL == "" && public {
		add("ok", title, "Not needed: Ona uses public relays (Settings, Relay). Senders deliver to the relays your record lists, and the files you send go to public file servers.")
		return
	}
	if in.ownURL == "" {
		add("warn", title, "The relay address isn't set (below), so people outside can't deliver here, and you can't send files.")
		return
	}
	u, err := url.Parse(in.ownURL)
	if err != nil || u.Hostname() == "" {
		add("fail", title, fmt.Sprintf("The relay address %q isn't a valid address.", in.ownURL))
		return
	}
	host, scheme, port := u.Hostname(), "https", u.Port()
	if u.Scheme == "ws" {
		scheme = "http"
	}
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[scheme]
	}

	// Its address, as Handshake-aware resolvers (Dit) see it
	ctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		found, err := in.addresses(ctx, host)
		if err != nil || len(found) == 0 {
			add("fail", title, fmt.Sprintf("%s doesn't resolve to an address: publish the A record Castell gives you for it.", host))
			return
		}
		ips = found
	}
	anyPublic := false
	for _, ip := range ips {
		if publicIP(ip) {
			anyPublic = true
		}
	}

	b := make([]byte, 16)
	rand.Read(b)
	token := hex.EncodeToString(b)
	probes.Store(token, true)
	defer probes.Delete(token)

	var lastErr error
	reached := ""
	for _, ip := range ips {
		addr := net.JoinHostPort(ip.String(), port)
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, network, addr)
			},
			// Castell's certificates are vouched for by DANE (TLSA), not a CA;
			// the token in the answer is what proves it's this relay
			TLSClientConfig: &tls.Config{ServerName: host, InsecureSkipVerify: true},
		}}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+net.JoinHostPort(host, port)+probePath+token, nil)
		res, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		res.Body.Close()
		if res.StatusCode == http.StatusOK && string(body) == "ona-check "+token {
			reached = ip.String()
			break
		}
		lastErr = fmt.Errorf("%s answered, but it isn't this relay (%s)", host, res.Status)
	}

	where := scheme + "://" + u.Host
	switch {
	case reached != "" && !anyPublic:
		add("warn", title, fmt.Sprintf("Reached this relay at %s, but it's on a private address (%s): only your own network can deliver here. Publish your public IP in its A record.", where, reached))
	case reached != "":
		detail := fmt.Sprintf("Reached this relay at %s (%s). The files you send are served from there too.", where, reached)
		if ownListed != nil && !*ownListed {
			detail += " It isn't in your inbox= list yet, though."
		}
		add("ok", title, detail)
	case !anyPublic:
		add("fail", title, fmt.Sprintf("%s resolves only to private addresses (%s), so people outside can't reach it, and from here it didn't answer: %v.", host, joinIPs(ips), lastErr))
	default:
		add("warn", title, fmt.Sprintf("Couldn't reach %s at %s: %v. Check that port 443 of your network reaches Castell, and that Castell forwards %s to port 4848 of your Umbrel. Some routers can't reach their own public address from inside: if everything looks right, test from outside your network.", where, joinIPs(ips), lastErr, host))
	}
}

func joinIPs(ips []net.IP) string {
	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = ip.String()
	}
	return strings.Join(out, ", ")
}

// addresses: a name's addresses, as Handshake-aware resolvers see it
func (in *Inbox) addresses(ctx context.Context, host string) ([]net.IP, error) {
	if in.lookupIP != nil {
		return in.lookupIP(ctx, host)
	}
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// SetLookupIP: how the address check finds a name's addresses (Dit on the
// Umbrel); nil means the system's resolver.
func (in *Inbox) SetLookupIP(lookup func(ctx context.Context, host string) ([]net.IP, error)) {
	in.lookupIP = lookup
}
