package main

// Windows Hello before Ona shows your secret key, as the phone asks for its
// screen lock: Windows' UserConsentVerifier (face, fingerprint or the
// Hello PIN), through the interface it offers desktop apps
// (IUserConsentVerifierInterop), so its prompt belongs to Ona's window.
// Go has no WinRT bindings: the calls below are the COM interfaces' own.

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	combase                 = windows.NewLazySystemDLL("combase.dll")
	procRoGetActivationFact = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString = combase.NewProc("WindowsDeleteString")
	ole32                   = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32.NewProc("CoUninitialize")
	iidUserConsentInterop   = windows.GUID{Data1: 0x39E050C3, Data2: 0x4E74, Data3: 0x441A, Data4: [8]byte{0x8D, 0xC0, 0xB8, 0x11, 0x04, 0xDF, 0x94, 0x9C}}
	iidAsyncInfo            = windows.GUID{Data1: 0x00000036, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidAsyncVerification    = pinterfaceIID("pinterface({9fc2b0bb-e446-44e2-aa61-9cab8f636af2};enum(Windows.Security.Credentials.UI.UserConsentVerificationResult;i4))")
	pinterfaceNamespace     = [16]byte{0x11, 0xf4, 0x7a, 0xd5, 0x7b, 0x73, 0x42, 0xc0, 0xab, 0xae, 0x87, 0x8b, 0x1e, 0x16, 0xad, 0xee}
)

// UserConsentVerificationResult
const (
	helloVerified = iota
	helloDeviceNotPresent
	helloNotConfigured
	helloDisabledByPolicy
	helloDeviceBusy
	helloRetriesExhausted
	helloCanceled
)

// helloSays: what the page says for each answer; "" for Verified and
// Canceled (you know you cancelled)
func helloSays(result int32) string {
	switch result {
	case helloVerified, helloCanceled:
		return ""
	case helloDeviceNotPresent, helloNotConfigured:
		return "Set up Windows Hello first (a PIN is enough), in Windows' Settings, Accounts, Sign-in options: Ona shows your secret key only after Windows Hello."
	case helloDisabledByPolicy:
		return "Windows Hello is turned off on this computer by its administrator, so Ona can't show your secret key."
	case helloDeviceBusy:
		return "Windows Hello is busy: try again in a moment."
	case helloRetriesExhausted:
		return "Too many tries: try again later."
	}
	return fmt.Sprintf("Windows Hello answered %d.", result)
}

// askHello shows Windows Hello's prompt over the window and waits for it.
func askHello(hwnd uintptr, message string) (int32, error) {
	type answer struct {
		result int32
		err    error
	}
	done := make(chan answer, 1)
	// COM wants the thread it was started on
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		r, err := askHelloHere(hwnd, message)
		done <- answer{r, err}
	}()
	a := <-done
	return a.result, a.err
}

func askHelloHere(hwnd uintptr, message string) (int32, error) {
	const coinitMultithreaded = 0
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
		return 0, fmt.Errorf("COM: %#x", hr)
	}
	defer procCoUninitialize.Call()

	class, err := hstring("Windows.Security.Credentials.UI.UserConsentVerifier")
	if err != nil {
		return 0, err
	}
	defer procWindowsDeleteString.Call(class)
	var interop unsafe.Pointer
	if hr, _, _ := procRoGetActivationFact.Call(class, uintptr(unsafe.Pointer(&iidUserConsentInterop)), uintptr(unsafe.Pointer(&interop))); int32(hr) < 0 {
		return 0, fmt.Errorf("Windows Hello isn't available here (%#x)", hr)
	}
	defer release(interop)

	msg, err := hstring(message)
	if err != nil {
		return 0, err
	}
	defer procWindowsDeleteString.Call(msg)
	// IUserConsentVerifierInterop::RequestVerificationForWindowAsync, after
	// IInspectable's six methods
	var op unsafe.Pointer
	if hr := call(interop, 6, hwnd, msg, uintptr(unsafe.Pointer(&iidAsyncVerification)), uintptr(unsafe.Pointer(&op))); int32(hr) < 0 {
		return 0, fmt.Errorf("Windows Hello didn't start (%#x)", hr)
	}
	defer release(op)

	// Wait for it: IAsyncInfo's status. Polling spares us a COM object of
	// our own for the completion handler; the prompt takes seconds anyway.
	var info unsafe.Pointer
	if hr := call(op, 0, uintptr(unsafe.Pointer(&iidAsyncInfo)), uintptr(unsafe.Pointer(&info))); int32(hr) < 0 {
		return 0, fmt.Errorf("Windows Hello: %#x", hr)
	}
	defer release(info)
	const started, completed = 0, 1
	for {
		var status int32
		if hr := call(info, 7, uintptr(unsafe.Pointer(&status))); int32(hr) < 0 {
			return 0, fmt.Errorf("Windows Hello: %#x", hr)
		}
		if status == completed {
			break
		}
		if status != started { // cancelled or failed
			var code int32
			call(info, 8, uintptr(unsafe.Pointer(&code)))
			return 0, fmt.Errorf("Windows Hello failed (%#x)", uint32(code))
		}
		time.Sleep(50 * time.Millisecond)
	}
	// IAsyncOperation<UserConsentVerificationResult>::GetResults
	var result int32
	if hr := call(op, 8, uintptr(unsafe.Pointer(&result))); int32(hr) < 0 {
		return 0, fmt.Errorf("Windows Hello: %#x", hr)
	}
	return result, nil
}

// call: method n of a COM object's vtable
func call(obj unsafe.Pointer, n int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(n)*unsafe.Sizeof(uintptr(0))))
	hr, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return hr
}

func release(obj unsafe.Pointer) { call(obj, 2) }

func hstring(s string) (uintptr, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	if hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h))); int32(hr) < 0 {
		return 0, fmt.Errorf("WindowsCreateString: %#x", hr)
	}
	return h, nil
}

// pinterfaceIID: the IID of a parameterized WinRT interface, such as
// IAsyncOperation<T>, from its signature: a version 5 UUID (SHA-1) in
// WinRT's own namespace.
func pinterfaceIID(signature string) windows.GUID {
	h := sha1.New()
	h.Write(pinterfaceNamespace[:])
	h.Write([]byte(signature))
	sum := h.Sum(nil)
	sum[6] = sum[6]&0x0f | 0x50
	sum[8] = sum[8]&0x3f | 0x80
	var g windows.GUID
	g.Data1 = binary.BigEndian.Uint32(sum[0:4])
	g.Data2 = binary.BigEndian.Uint16(sum[4:6])
	g.Data3 = binary.BigEndian.Uint16(sum[6:8])
	copy(g.Data4[:], sum[8:16])
	return g
}
