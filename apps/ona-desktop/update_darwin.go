package main

// Ona for Mac updates itself: the release's zip (checked against its signed
// manifest by the updater) unpacked beside Ona.app, checked again (Ona's ID,
// its signature whole), and swapped in by renaming, so Ona.app is always
// one whole version. Then the new Ona opens and this one quits. Downloaded
// by Ona, not a browser, it carries no quarantine mark: macOS doesn't ask
// to allow it again.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const bundleID = "io.github.galetaire.ona"

// moveToApplications: opened from where it was downloaded, macOS runs Ona
// from a temporary, read-only copy (App Translocation), gone after a restart
const moveToApplications = "Move Ona to your Applications folder first, and open it from there: until then macOS runs it from a temporary copy."

func translocated(path string) bool { return strings.Contains(path, "/AppTranslocation/") }

// appBundle: the Ona.app this Ona runs from; "" when it runs from a plain
// file (built from source)
func appBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if e, err := filepath.EvalSymlinks(exe); err == nil {
		exe = e
	}
	macOS := filepath.Dir(exe)
	app := filepath.Dir(filepath.Dir(macOS))
	if filepath.Base(macOS) != "MacOS" || filepath.Ext(app) != ".app" {
		return ""
	}
	return app
}

func canUpdate() bool { return appBundle() != "" }

func installUpdate(path string, quit func()) error {
	target := appBundle()
	switch {
	case target == "":
		return errors.New("this Ona isn't Ona.app, so it can't replace itself")
	case translocated(target):
		return errors.New(moveToApplications)
	}
	if err := replaceBundle(target, path); err != nil {
		return fmt.Errorf("Ona couldn't replace %s (%v): download the new Ona from the release's page instead", target, err)
	}
	os.RemoveAll(filepath.Dir(path))
	return startUpdated(filepath.Join(target, "Contents", "MacOS", "Ona"), quit)
}

// replaceBundle: the zip's Ona.app takes target's place. Unpacked in a
// hidden folder beside it (the same disk, so renaming is instant), checked,
// then the old one renamed away and the new one in; the old one is removed
// with the folder.
func replaceBundle(target, zip string) error {
	dir, err := os.MkdirTemp(filepath.Dir(target), ".ona-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if out, err := exec.Command("ditto", "-x", "-k", zip, dir).CombinedOutput(); err != nil {
		return fmt.Errorf("unpacking it: %v %s", err, bytes.TrimSpace(out))
	}
	app := filepath.Join(dir, "Ona.app")
	if err := checkBundle(app); err != nil {
		return err
	}
	old := filepath.Join(dir, "old.app")
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(app, target); err != nil {
		if back := os.Rename(old, target); back != nil {
			return fmt.Errorf("%v, and putting the old one back: %v", err, back)
		}
		return err
	}
	return nil
}

// checkBundle: Ona's ID, and a signature that covers the whole app
func checkBundle(app string) error {
	id, err := exec.Command("plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		return fmt.Errorf("the update has no Ona.app: %v", err)
	}
	if got := strings.TrimSpace(string(id)); got != bundleID {
		return fmt.Errorf("the update is %q, not Ona", got)
	}
	if out, err := exec.Command("codesign", "--verify", "--strict", app).CombinedOutput(); err != nil {
		return fmt.Errorf("the update's signature: %v %s", err, bytes.TrimSpace(out))
	}
	return nil
}
