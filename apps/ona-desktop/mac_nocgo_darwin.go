//go:build darwin && !cgo

package main

// Without cgo (vetting the Mac's code from another system, Wails' purego
// build): none of mac_darwin.go's pieces, each failing plainly

const haveKeychain = false

func keychainGet(string, string) ([]byte, int)       { return nil, errSecNotAvailable }
func keychainPut(string, string, string, []byte) int { return errSecNotAvailable }
func keychainRemove(string, string) int              { return errSecNotAvailable }
func keychainMessage(int) string                     { return "" }
func macAuthenticate(string) int                     { return laBiometryNotAvailable }
func macSetSharing(uintptr, bool)                    {}
func macCopyConcealed(string) int64                  { return 0 }
func macClearIfUnchanged(int64)                      {}
