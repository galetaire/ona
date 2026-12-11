package ona

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// An alias: given, tidied, changed, taken away, kept across a restart, and
// gone with the person when they're forgotten.
func TestAliases(t *testing.T) {
	me, marc, carla := newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	open := func(dir string) *Inbox {
		in, err := NewInbox(dir, mapLookup(nil), here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	in := open(t.TempDir())
	if err := in.SetAlias(marc.pk, "  Marc \n  Nadal‮\u0000 "); err != nil {
		t.Fatal(err)
	}
	if got := in.Status().Aliases[marc.pk]; got != "Marc Nadal" {
		t.Fatalf("given: %q", got)
	}
	// Sixty characters, whatever their bytes, and no more
	if err := in.SetAlias(carla.pk, strings.Repeat("ç", maxAlias)); err != nil {
		t.Error(err)
	}
	for _, bad := range [][2]string{{carla.pk, strings.Repeat("ç", maxAlias+1)}, {carla.pk, "Car\xffla"}, {"hi@marcnadal", "Marc"}, {"", "Marc"}} {
		if err := in.SetAlias(bad[0], bad[1]); err == nil {
			t.Errorf("took %q for %q", bad[1], bad[0])
		}
	}
	if err := in.SetAlias(carla.pk, "Carla"); err != nil {
		t.Fatal(err)
	}
	in = open(in.dataDir)
	if a := in.Status().Aliases; len(a) != 2 || a[marc.pk] != "Marc Nadal" || a[carla.pk] != "Carla" {
		t.Fatalf("after a restart: %v", a)
	}
	// Blank takes it away
	if err := in.SetAlias(carla.pk, " ​ "); err != nil {
		t.Fatal(err)
	}
	if _, ok := in.Status().Aliases[carla.pk]; ok {
		t.Error("a blank alias stayed")
	}
	if err := in.Forget([]string{marc.pk}, nil, true); err != nil {
		t.Fatal(err)
	}
	if a := in.Status().Aliases; len(a) != 0 {
		t.Errorf("after forgetting them: %v", a)
	}

	// Through the API, only from Ona's own page
	f := apiOf{in}
	body := `{"pubkey": "` + marc.pk + `", "alias": "Marc"}`
	if code, _ := f.do("PUT", "/api/inbox/alias", body, nil); code != http.StatusForbidden {
		t.Errorf("without X-Ona: %d", code)
	}
	xona := map[string]string{"X-Ona": "1"}
	if code, out := f.do("PUT", "/api/inbox/alias", body, xona); code != http.StatusOK || out["aliases"].(map[string]any)[marc.pk] != "Marc" {
		t.Errorf("by the API: %d %v", code, out["aliases"])
	}
	if code, _ := f.do("PUT", "/api/inbox/alias", `{"pubkey": "x", "alias": "Marc"}`, xona); code != http.StatusBadRequest {
		t.Errorf("a bad key by the API: %d", code)
	}
	in.UseSigner(nil)
	if a := in.Status().Aliases; len(a) != 0 {
		t.Errorf("shown signed out: %v", a)
	}
}

// Your devices share aliases: one given, changed or taken away on one shows
// on the other. An Ona from before aliases passes them on, and has them
// once it's updated.
func TestAliasesSync(t *testing.T) {
	me, marc, carla := newKey(), newKey(), newKey()
	here := startOna(t, 0, me.pk)
	open := func(dir string) *Inbox {
		in, err := NewInbox(dir, mapLookup(nil), here.home(), here.url)
		if err != nil {
			t.Fatal(err)
		}
		in.UseSigner(signerFor(t, me))
		return in
	}
	set := func(in *Inbox, pk, alias string) {
		t.Helper()
		if err := in.SetAlias(pk, alias); err != nil {
			t.Fatal(err)
		}
	}
	a, b := open(t.TempDir()), open(t.TempDir())
	set(a, marc.pk, "Marc")
	set(a, carla.pk, "Carla")
	waitRefresh(t, a, false)
	if s := waitRefresh(t, b, false); s.Aliases[marc.pk] != "Marc" || s.Aliases[carla.pk] != "Carla" {
		t.Fatalf("on the other device: %v", s.Aliases)
	}
	set(b, marc.pk, "Marc Nadal")
	set(b, carla.pk, "")
	waitRefresh(t, b, false)
	s := waitRefresh(t, a, false)
	if _, ok := s.Aliases[carla.pk]; ok || s.Aliases[marc.pk] != "Marc Nadal" {
		t.Fatalf("changed there: %v", s.Aliases)
	}

	// An older Ona left it among what it didn't know
	dir := t.TempDir()
	old, _ := json.Marshal(inboxState{Contacts: map[string]string{marc.pk: "hi@marcnadal"},
		Extra:   map[string]string{"alias:" + marc.pk: `"Marc Nadal"`, "x:future": `1`},
		Changed: map[string]int64{"alias:" + marc.pk: 5}})
	if err := os.WriteFile(dir+"/inbox.json", old, 0o600); err != nil {
		t.Fatal(err)
	}
	c := open(dir)
	if s := c.Status(); s.Aliases[marc.pk] != "Marc Nadal" || s.Contacts[marc.pk] != "hi@marcnadal" {
		t.Errorf("updated: %v %v", s.Aliases, s.Contacts)
	}
	if len(c.state.Extra) != 1 || c.state.Extra["x:future"] != "1" || c.state.Changed["alias:"+marc.pk] != 5 {
		t.Errorf("updated: extra %v, changed %v", c.state.Extra, c.state.Changed)
	}

	// One that makes no sense is set aside, not shown
	odd := unflatten(map[string]string{"alias:x": `"Marc"`, "alias:" + marc.pk: `" Marc "`, "alias:" + carla.pk: `""`}, nil)
	if len(odd.Aliases) != 0 || len(odd.Extra) != 3 {
		t.Errorf("odd entries: %v, extra %v", odd.Aliases, odd.Extra)
	}
}
