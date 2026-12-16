package main

// The cache key in your desktop's keyring (GNOME Keyring, KWallet, or any
// other Secret Service, over D-Bus), as DPAPI keeps it on Windows. The
// keyring opens when you sign in to the desktop, so Ona asks nothing then;
// a locked one asks for its own password. Where no Secret Service runs, the
// key is a file only you can read, and Settings says so.

import (
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	secretsName    = "org.freedesktop.secrets"
	secretsPath    = dbus.ObjectPath("/org/freedesktop/secrets")
	secretsService = "org.freedesktop.Secret.Service"
	// How long a keyring's own prompt (its password) may take
	promptWait = 2 * time.Minute
)

// What the messages call it: "Ona's key is in your keyring (the Secret
// Service)"
const keyringName = "your keyring (the Secret Service)"

// secret is the Secret Service's Secret struct, (oayays)
type secret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

type keyring struct {
	conn    *dbus.Conn
	service dbus.BusObject
	session dbus.ObjectPath
}

// openKeyring: a session with the desktop's Secret Service, which D-Bus
// starts if it isn't running yet. errNoKeyring when there's none.
func openKeyring() (*keyring, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, errNoKeyring
	}
	var running bool
	conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, secretsName).Store(&running)
	if !running {
		var startable []string
		conn.BusObject().Call("org.freedesktop.DBus.ListActivatableNames", 0).Store(&startable)
		found := false
		for _, n := range startable {
			found = found || n == secretsName
		}
		if !found {
			conn.Close()
			return nil, errNoKeyring
		}
	}
	k := &keyring{conn: conn, service: conn.Object(secretsName, secretsPath)}
	var out dbus.Variant
	// "plain": the secret travels over your own session's bus
	if err := k.service.Call(secretsService+".OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&out, &k.session); err != nil {
		conn.Close()
		return nil, fmt.Errorf("the keyring: %w", err)
	}
	return k, nil
}

func (k *keyring) Close() {
	k.conn.Object(secretsName, k.session).Call("org.freedesktop.Secret.Session.Close", 0)
	k.conn.Close()
}

// find: the items with these attributes, unlocked or not
func (k *keyring) find(attrs map[string]string) ([]dbus.ObjectPath, error) {
	var unlocked, locked []dbus.ObjectPath
	if err := k.service.Call(secretsService+".SearchItems", 0, attrs).Store(&unlocked, &locked); err != nil {
		return nil, fmt.Errorf("the keyring: %w", err)
	}
	return append(unlocked, locked...), nil
}

// remove: the items with these attributes (a test's cleanup)
func (k *keyring) remove(attrs map[string]string) error {
	paths, err := k.find(attrs)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if err := k.conn.Object(secretsName, p).Call("org.freedesktop.Secret.Item.Delete", 0).Err; err != nil {
			return fmt.Errorf("the keyring: %w", err)
		}
	}
	return nil
}

// get: the secret of the item with these attributes; nil if there's none
func (k *keyring) get(attrs map[string]string) ([]byte, error) {
	var unlocked, locked []dbus.ObjectPath
	if err := k.service.Call(secretsService+".SearchItems", 0, attrs).Store(&unlocked, &locked); err != nil {
		return nil, fmt.Errorf("the keyring: %w", err)
	}
	if len(unlocked) == 0 && len(locked) > 0 {
		var err error
		if unlocked, err = k.unlock(locked[:1]); err != nil {
			return nil, err
		}
	}
	if len(unlocked) == 0 {
		return nil, nil
	}
	var s secret
	if err := k.conn.Object(secretsName, unlocked[0]).Call("org.freedesktop.Secret.Item.GetSecret", 0, k.session).Store(&s); err != nil {
		return nil, fmt.Errorf("the keyring: %w", err)
	}
	return s.Value, nil
}

// put: a new item, in the keyring the desktop uses by default
func (k *keyring) put(label string, attrs map[string]string, value []byte) error {
	var collection dbus.ObjectPath
	if err := k.service.Call(secretsService+".ReadAlias", 0, "default").Store(&collection); err != nil {
		return fmt.Errorf("the keyring: %w", err)
	}
	if collection == "/" {
		return errors.New("the keyring has no default collection to keep Ona's key in")
	}
	if _, err := k.unlock([]dbus.ObjectPath{collection}); err != nil {
		return err
	}
	props := map[string]dbus.Variant{
		"org.freedesktop.Secret.Item.Label":      dbus.MakeVariant(label),
		"org.freedesktop.Secret.Item.Attributes": dbus.MakeVariant(attrs),
	}
	var item, prompt dbus.ObjectPath
	s := secret{Session: k.session, Parameters: []byte{}, Value: value, ContentType: "application/octet-stream"}
	if err := k.conn.Object(secretsName, collection).Call("org.freedesktop.Secret.Collection.CreateItem", 0, props, s, true).Store(&item, &prompt); err != nil {
		return fmt.Errorf("the keyring: %w", err)
	}
	if prompt != "/" {
		if _, err := k.prompt(prompt); err != nil {
			return err
		}
	}
	return nil
}

// unlock: these objects, through the keyring's own prompt if it needs one
func (k *keyring) unlock(objects []dbus.ObjectPath) ([]dbus.ObjectPath, error) {
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := k.service.Call(secretsService+".Unlock", 0, objects).Store(&unlocked, &prompt); err != nil {
		return nil, fmt.Errorf("the keyring: %w", err)
	}
	if prompt == "/" {
		return unlocked, nil
	}
	result, err := k.prompt(prompt)
	if err != nil {
		return nil, err
	}
	paths, _ := result.Value().([]dbus.ObjectPath)
	return paths, nil
}

// prompt shows the keyring's prompt and waits for its answer
func (k *keyring) prompt(path dbus.ObjectPath) (dbus.Variant, error) {
	match := []dbus.MatchOption{dbus.WithMatchObjectPath(path), dbus.WithMatchInterface("org.freedesktop.Secret.Prompt"), dbus.WithMatchMember("Completed")}
	if err := k.conn.AddMatchSignal(match...); err != nil {
		return dbus.Variant{}, fmt.Errorf("the keyring: %w", err)
	}
	defer k.conn.RemoveMatchSignal(match...)
	signals := make(chan *dbus.Signal, 4)
	k.conn.Signal(signals)
	defer k.conn.RemoveSignal(signals)
	if err := k.conn.Object(secretsName, path).Call("org.freedesktop.Secret.Prompt.Prompt", 0, "").Err; err != nil {
		return dbus.Variant{}, fmt.Errorf("the keyring: %w", err)
	}
	timeout := time.After(promptWait)
	for {
		select {
		case s := <-signals:
			if s.Path != path || len(s.Body) < 2 {
				continue
			}
			if dismissed, _ := s.Body[0].(bool); dismissed {
				return dbus.Variant{}, errors.New("the keyring wasn't unlocked")
			}
			result, _ := s.Body[1].(dbus.Variant)
			return result, nil
		case <-timeout:
			return dbus.Variant{}, errors.New("the keyring's prompt went unanswered")
		}
	}
}
