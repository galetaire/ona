package main

// While your secret key is on the screen, and when you copy it, Windows
// treats it as the phone does: the window is kept out of screenshots,
// screen recordings and screen sharing, and the copy stays out of the
// clipboard history (Win+V) and the cloud clipboard, and is cleared a
// minute later if it's still there.

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                         = windows.NewLazySystemDLL("user32.dll")
	procSetWindowDisplayAffinity   = user32.NewProc("SetWindowDisplayAffinity")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormat    = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	kernel32                       = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory              = kernel32.NewProc("RtlMoveMemory")
)

// hideFromCapture: on, screenshots and recordings show the window empty
func hideFromCapture(hwnd uintptr, on bool) error {
	const wdaNone, wdaExcludeFromCapture = 0x00, 0x11
	affinity := uintptr(wdaNone)
	if on {
		affinity = wdaExcludeFromCapture
	}
	if ok, _, err := procSetWindowDisplayAffinity.Call(hwnd, affinity); ok == 0 {
		return err
	}
	return nil
}

// copySecret puts text on the clipboard, marked so Windows keeps it out of
// the history and the cloud, and clears it after a while unless something
// else was copied since.
func copySecret(hwnd uintptr, text string, clearAfter time.Duration) error {
	seq, err := setClipboard(hwnd, text)
	if err != nil {
		return err
	}
	time.AfterFunc(clearAfter, func() {
		if now, _, _ := procGetClipboardSequenceNumber.Call(); now == seq && openClipboard(hwnd) {
			procEmptyClipboard.Call()
			procCloseClipboard.Call()
		}
	})
	return nil
}

func setClipboard(hwnd uintptr, text string) (uintptr, error) {
	if !openClipboard(hwnd) {
		return 0, errors.New("another program is using the clipboard")
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return 0, err
	}
	const cfUnicodeText = 13
	if err := setClipboardData(cfUnicodeText, unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2)); err != nil {
		return 0, err
	}
	// Windows' own marks: not in Win+V's history, not synced, not seen by
	// clipboard monitors
	zero := []byte{0, 0, 0, 0}
	for name, data := range map[string][]byte{
		"CanIncludeInClipboardHistory":                 zero,
		"CanUploadToCloudClipboard":                    zero,
		"ExcludeClipboardContentFromMonitorProcessing": zero,
	} {
		n, _ := windows.UTF16PtrFromString(name)
		if format, _, _ := procRegisterClipboardFormat.Call(uintptr(unsafe.Pointer(n))); format != 0 {
			setClipboardData(format, data)
		}
	}
	seq, _, _ := procGetClipboardSequenceNumber.Call()
	return seq, nil
}

// openClipboard: another program may hold it for a moment
func openClipboard(hwnd uintptr) bool {
	for range 10 {
		if ok, _, _ := procOpenClipboard.Call(hwnd); ok != 0 {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func setClipboardData(format uintptr, data []byte) error {
	const gmemMoveable = 0x0002
	mem, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if mem == 0 {
		return err
	}
	p, _, err := procGlobalLock.Call(mem)
	if p == 0 {
		procGlobalFree.Call(mem)
		return err
	}
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	procGlobalUnlock.Call(mem)
	// The clipboard owns it now
	if h, _, err := procSetClipboardData.Call(format, mem); h == 0 {
		procGlobalFree.Call(mem)
		return err
	}
	return nil
}

// openURL: Windows' default app for the link (linkOut checked it)
func openURL(u string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return err
	}
	const swShowNormal = 1
	return windows.ShellExecute(0, verb, file, nil, nil, swShowNormal)
}
