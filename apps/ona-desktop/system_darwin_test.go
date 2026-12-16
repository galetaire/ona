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
