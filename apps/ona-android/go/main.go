// onad: Ona's engine on Android. The app runs it as a native library
// (libonad.so) and shows the inbox page it serves on the phone's loopback.
//
//   - The engine is packages/ona-app, shared with the Windows app: Ona's
//     inbox (package ona, the same code as on the Umbrel) with your relay or
//     public relays as its home, and Handshake names proven on the phone by
//     ShakePortal's engine (hns).
//   - The app writes one line of JSON to stdin first ({"token", "cacheKey"});
//     closing stdin stops onad. onad prints "@listening <addr>" once its
//     page is up.
//   - Then the pipes carry a signer app's work (NIP-55,
//     packages/ona-app/nip55.go): onad's requests on stdout, the app's
//     answers on stdin. The log is stderr.
package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	onaapp "github.com/galetaire/ona/packages/ona-app"
)

// startup is the app's first line on stdin.
type startup struct {
	// Every request must carry it (a cookie for the page, a header for the app)
	Token string `json:"token"`
	// 32 bytes, hex: the opened-mail cache's key, kept by the Android Keystore
	CacheKey string `json:"cacheKey"`
	// Known only to the app's own code: showing your secret key needs it
	NativeToken string `json:"nativeToken,omitempty"`
	// Debug builds only: sign with this key instead of Clau
	TestKey string `json:"testKey,omitempty"`
}

func main() {
	log.SetFlags(0)
	listen := flag.String("listen", "127.0.0.1:0", "address to listen on (loopback)")
	dataDir := flag.String("data", ".", "where the inbox and the headers are kept")
	tldFile := flag.String("tlds", "icann-tlds.txt", "IANA's TLD list")
	dnsFile := flag.String("dns-file", "", "a file listing the network's DNS servers (comma-separated), for this process's own lookups; the app rewrites it when the network changes")
	flag.Parse()
	if *dnsFile != "" {
		useDNSFile(*dnsFile)
		// The same servers carry a Handshake name's records when its own
		// nameservers can't be reached (a Wi-Fi that only lets devices reach
		// its own resolver, such as Dit)
		onaapp.NetworkResolvers = func() []string {
			data, _ := os.ReadFile(*dnsFile)
			return parseServers(string(data))
		}
	}

	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if err != nil {
		log.Fatalf("no startup line on stdin: %v", err)
	}
	var cfg startup
	if err := json.Unmarshal([]byte(line), &cfg); err != nil || len(cfg.Token) < 32 {
		log.Fatal("the startup line needs a token of 32 characters or more")
	}
	cacheKey, err := hex.DecodeString(cfg.CacheKey)
	if err != nil || len(cacheKey) != 32 {
		log.Fatal("the startup line needs a 32-byte cache key, in hex")
	}

	ctx, stop := context.WithCancel(context.Background())
	bridge := onaapp.NewAppBridge(os.Stdout)
	// The app holds our stdin open, for a signer app's answers: when it
	// closes, we're done
	go func() {
		bridge.Serve(in)
		stop()
	}()

	hdir := filepath.Join(*dataDir, "hns")
	os.MkdirAll(hdir, 0o700)
	lookup, err := onaapp.StartHandshake(ctx, hdir, *tldFile)
	if err != nil {
		log.Fatal(err)
	}
	e, err := onaapp.New(onaapp.Config{DataDir: *dataDir, Lookup: lookup, CacheKey: cacheKey, Token: cfg.Token,
		NativeToken: cfg.NativeToken, App: "android", Bridge: bridge})
	if err != nil {
		log.Fatal(err)
	}
	if cfg.TestKey != "" {
		if err := e.UseTestKey(cfg.TestKey); err != nil {
			log.Fatal(err)
		}
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	if host, _, _ := net.SplitHostPort(ln.Addr().String()); !net.ParseIP(host).IsLoopback() {
		log.Fatal("onad only listens on the loopback")
	}
	srv := &http.Server{Handler: e, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	bridge.Println("@listening " + ln.Addr().String())
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
	e.Close()
}

// useDNSFile: a Linux binary on Android has no /etc/resolv.conf, so the
// app writes the network's DNS servers to file, read at each lookup (the
// network changes: Wi-Fi, mobile data).
func useDNSFile(file string) {
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			data, _ := os.ReadFile(file)
			servers := parseServers(string(data))
			if len(servers) == 0 {
				return nil, errors.New("no DNS servers: is the phone online?")
			}
			d := net.Dialer{Timeout: 5 * time.Second}
			var lastErr error
			for _, server := range servers {
				conn, err := d.DialContext(ctx, network, server)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
}

func parseServers(list string) []string {
	var out []string
	for _, s := range strings.Split(list, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(s); err != nil {
			s = net.JoinHostPort(strings.Trim(s, "[]"), "53")
		}
		out = append(out, s)
	}
	return out
}
