//go:build darwin && cgo

package main

// What Ona for Mac asks of macOS itself (docs/ona-mac.md, phase 2): the
// Keychain, Touch ID or the password, the window kept out of screenshots,
// and the clipboard. The Go around it is in keychain_darwin.go and
// system_darwin.go; mac_nocgo_darwin.go stands in where there's no cgo
// (vetting the Mac's code from another system).

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Security -framework LocalAuthentication -framework AppKit
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <stdbool.h>
#import <Foundation/Foundation.h>
#import <Security/Security.h>
#import <LocalAuthentication/LocalAuthentication.h>
#import <AppKit/AppKit.h>

// A generic password of Ona's, by service and account
static NSDictionary *onaItem(const char *service, const char *account) {
	return @{(__bridge id)kSecClass: (__bridge id)kSecClassGenericPassword,
		(__bridge id)kSecAttrService: [NSString stringWithUTF8String:service],
		(__bridge id)kSecAttrAccount: [NSString stringWithUTF8String:account]};
}

static int onaKeychainGet(const char *service, const char *account, void **out, int *n) {
	NSMutableDictionary *q = [onaItem(service, account) mutableCopy];
	q[(__bridge id)kSecReturnData] = @YES;
	q[(__bridge id)kSecMatchLimit] = (__bridge id)kSecMatchLimitOne;
	CFTypeRef result = NULL;
	OSStatus st = SecItemCopyMatching((__bridge CFDictionaryRef)q, &result);
	if (st != errSecSuccess) {
		return st;
	}
	NSData *d = (__bridge_transfer NSData *)result;
	*n = (int)d.length;
	*out = malloc(d.length > 0 ? d.length : 1);
	memcpy(*out, d.bytes, d.length);
	return 0;
}

static int onaKeychainPut(const char *service, const char *account, const char *label, const void *value, int n) {
	NSMutableDictionary *q = [onaItem(service, account) mutableCopy];
	q[(__bridge id)kSecAttrLabel] = [NSString stringWithUTF8String:label];
	q[(__bridge id)kSecValueData] = [NSData dataWithBytes:value length:n];
	return SecItemAdd((__bridge CFDictionaryRef)q, NULL);
}

// Every item of that service and account (one at a time, as the Mac's
// older keychains delete)
static int onaKeychainRemove(const char *service, const char *account) {
	for (int i = 0; i < 16; i++) {
		OSStatus st = SecItemDelete((__bridge CFDictionaryRef)onaItem(service, account));
		if (st == errSecItemNotFound) {
			return 0;
		}
		if (st != errSecSuccess) {
			return st;
		}
	}
	return 0;
}

static char *onaKeychainMessage(int status) {
	CFStringRef s = SecCopyErrorMessageString(status, NULL);
	if (s == NULL) {
		return NULL;
	}
	NSString *m = (__bridge_transfer NSString *)s;
	return strdup(m.UTF8String);
}

// Touch ID, or the account's password where there's none: 0 when it's
// you, else LAError's code. Two minutes at most, then it's cancelled.
static int onaAuthenticate(const char *reason) {
	LAContext *ctx = [[LAContext alloc] init];
	NSError *err = nil;
	if (![ctx canEvaluatePolicy:LAPolicyDeviceOwnerAuthentication error:&err]) {
		return err != nil ? (int)err.code : LAErrorPasscodeNotSet;
	}
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	__block int code = 0;
	[ctx evaluatePolicy:LAPolicyDeviceOwnerAuthentication
	    localizedReason:[NSString stringWithUTF8String:reason]
	              reply:^(BOOL ok, NSError *e) {
		code = ok ? 0 : (e != nil ? (int)e.code : LAErrorAuthenticationFailed);
		dispatch_semaphore_signal(done);
	}];
	if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 120 * NSEC_PER_SEC)) != 0) {
		[ctx invalidate];
		dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
	}
	return code;
}

// The window left out of screenshots, recordings and screen sharing
static void onaSetSharing(uintptr_t window, bool hidden) {
	NSWindow *w = (__bridge NSWindow *)(void *)window;
	w.sharingType = hidden ? NSWindowSharingNone : NSWindowSharingReadOnly;
}

// text on the clipboard of this Mac only (not Universal Clipboard), marked
// concealed and transient for clipboard managers (nspasteboard.org), the
// marks first. The pasteboard's change count after it, 0 if it failed.
static long onaCopyConcealed(const char *text) {
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
	[pb setData:[NSData data] forType:@"org.nspasteboard.ConcealedType"];
	[pb setData:[NSData data] forType:@"org.nspasteboard.TransientType"];
	if (![pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString]) {
		return 0;
	}
	return (long)pb.changeCount;
}

// The clipboard emptied, unless something else was copied since
static void onaClearIfUnchanged(long count) {
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	if ((long)pb.changeCount == count) {
		[pb clearContents];
	}
}
*/
import "C"

import "unsafe"

const haveKeychain = true

// keychainGet: the item's data, or the Security framework's status
func keychainGet(service, account string) ([]byte, int) {
	cs, ca := C.CString(service), C.CString(account)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	var out unsafe.Pointer
	var n C.int
	if st := C.onaKeychainGet(cs, ca, &out, &n); st != 0 {
		return nil, int(st)
	}
	defer C.free(out)
	return C.GoBytes(out, n), 0
}

func keychainPut(service, account, label string, value []byte) int {
	cs, ca, cl := C.CString(service), C.CString(account), C.CString(label)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(cl))
	cv := C.CBytes(value)
	defer C.free(cv)
	return int(C.onaKeychainPut(cs, ca, cl, cv, C.int(len(value))))
}

func keychainRemove(service, account string) int {
	cs, ca := C.CString(service), C.CString(account)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	return int(C.onaKeychainRemove(cs, ca))
}

// keychainMessage: the Security framework's words for a status
func keychainMessage(status int) string {
	m := C.onaKeychainMessage(C.int(status))
	if m == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(m))
	return C.GoString(m)
}

func macAuthenticate(reason string) int {
	cr := C.CString(reason)
	defer C.free(unsafe.Pointer(cr))
	return int(C.onaAuthenticate(cr))
}

// macSetSharing: on the main thread (windowSystem.onWindow)
func macSetSharing(window uintptr, hidden bool) {
	C.onaSetSharing(C.uintptr_t(window), C.bool(hidden))
}

func macCopyConcealed(text string) int64 {
	ct := C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	return int64(C.onaCopyConcealed(ct))
}

func macClearIfUnchanged(count int64) { C.onaClearIfUnchanged(C.long(count)) }
