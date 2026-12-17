package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLaunchAgent(t *testing.T) {
	exe := "/Applications/Ona & <Co>.app/Contents/MacOS/Ona"
	file := filepath.Join(t.TempDir(), "agent.plist")
	if err := os.WriteFile(file, []byte(launchAgent(exe, "/Users/me/Ona data")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("plutil", "-lint", file).CombinedOutput(); err != nil {
		t.Fatalf("plutil: %v %s", err, out)
	}
	for i, want := range []string{exe, "-tray", "-data", "/Users/me/Ona data"} {
		out, err := exec.Command("plutil", "-extract", "ProgramArguments."+string(rune('0'+i)), "raw", file).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Errorf("argument %d: %q, %v; want %q", i, got, err, want)
		}
	}
	if strings.Contains(launchAgent(exe, ""), "-data") {
		t.Error("-data without a data folder")
	}
}

// Touch ID needs a person, so its answers are tested instead
func TestLAResult(t *testing.T) {
	for code, want := range map[int]int32{
		0: helloVerified, laUserCancel: helloCanceled, laSystemCancel: helloCanceled, laAppCancel: helloCanceled,
		laAuthenticationFailed: helloRetriesExhausted, laBiometryLockout: helloRetriesExhausted,
		laPasscodeNotSet: helloNotConfigured, laBiometryNotAvailable: helloDeviceNotPresent, -1004: helloDeviceNotPresent,
	} {
		if got := laResult(code); got != want {
			t.Errorf("laResult(%d) = %d, want %d", code, got, want)
		}
		if got := helloSays(laResult(code)); (got == "") != (want == helloVerified || want == helloCanceled) {
			t.Errorf("helloSays for %d: %q", code, got)
		}
	}
}

// The clipboard, on CI's Mac (ONA_MAC_TEST=1: it replaces what you copied)
func TestCopyConcealed(t *testing.T) {
	if os.Getenv("ONA_MAC_TEST") != "1" {
		t.Skip("ONA_MAC_TEST=1 runs it on this Mac's clipboard")
	}
	count := macCopyConcealed("nsec-for-a-test")
	if count == 0 {
		t.Fatal("not copied")
	}
	if out, _ := exec.Command("pbpaste").Output(); string(out) != "nsec-for-a-test" {
		t.Fatalf("pasted %q", out)
	}
	types, err := exec.Command("osascript", "-l", "JavaScript", "-e",
		"ObjC.import('AppKit'); ObjC.deepUnwrap($.NSPasteboard.generalPasteboard.types).join(' ')").Output()
	if err != nil || !strings.Contains(string(types), "org.nspasteboard.ConcealedType") || !strings.Contains(string(types), "org.nspasteboard.TransientType") {
		t.Errorf("its types: %s %v", types, err)
	}
	// Something else copied since: left as it is
	exec.Command("sh", "-c", "printf other | pbcopy").Run()
	time.Sleep(200 * time.Millisecond)
	macClearIfUnchanged(count)
	if out, _ := exec.Command("pbpaste").Output(); string(out) != "other" {
		t.Errorf("cleared what was copied since: %q", out)
	}
	// Unchanged: cleared
	count = macCopyConcealed("nsec-for-a-test")
	macClearIfUnchanged(count)
	if out, _ := exec.Command("pbpaste").Output(); len(out) != 0 {
		t.Errorf("not cleared: %q", out)
	}
}

// fakeOna: an app of that ID and version in dir, its program a copy of
// /usr/bin/true, signed ad hoc as build.sh signs Ona.app
func fakeOna(t *testing.T, dir, id, version string) string {
	t.Helper()
	app := filepath.Join(dir, "Ona.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>` + id + `</string>
<key>CFBundleExecutable</key><string>Ona</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
</dict></plist>
`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	prog, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "Ona"), prog, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v %s", err, out)
	}
	return app
}

// zipOf: the app zipped as build.sh zips Ona.app
func zipOf(t *testing.T, app string) string {
	t.Helper()
	zip := filepath.Join(t.TempDir(), "update.zip")
	if out, err := exec.Command("ditto", "-c", "-k", "--keepParent", app, zip).CombinedOutput(); err != nil {
		t.Fatalf("ditto: %v %s", err, out)
	}
	return zip
}

func versionOf(t *testing.T, app string) string {
	t.Helper()
	out, err := exec.Command("plutil", "-extract", "CFBundleShortVersionString", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestReplaceBundle(t *testing.T) {
	apps := t.TempDir()
	target := fakeOna(t, apps, bundleID, "1")
	if err := replaceBundle(target, zipOf(t, fakeOna(t, t.TempDir(), bundleID, "2"))); err != nil {
		t.Fatal(err)
	}
	if v := versionOf(t, target); v != "2" {
		t.Fatalf("version %s after the update", v)
	}
	if err := checkBundle(target); err != nil {
		t.Fatalf("the new one in place: %v", err)
	}
	// Refused, Ona left as it is: another app, one changed after it was
	// signed, and a file that isn't a zip
	other := zipOf(t, fakeOna(t, t.TempDir(), "com.example.other", "3"))
	changed := fakeOna(t, t.TempDir(), bundleID, "4")
	f, err := os.OpenFile(filepath.Join(changed, "Contents", "MacOS", "Ona"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("more"))
	f.Close()
	notZip := filepath.Join(t.TempDir(), "update.zip")
	os.WriteFile(notZip, []byte("not a zip"), 0o644)
	for name, zip := range map[string]string{"another app": other, "changed after signing": zipOf(t, changed), "not a zip": notZip} {
		if err := replaceBundle(target, zip); err == nil {
			t.Errorf("%s: taken", name)
		}
		if v := versionOf(t, target); v != "2" {
			t.Errorf("%s: version %s", name, v)
		}
	}
	// Nothing left beside it
	if entries, _ := os.ReadDir(apps); len(entries) != 1 {
		t.Errorf("left beside Ona.app: %v", entries)
	}
}
