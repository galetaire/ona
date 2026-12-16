//go:build !darwin

package main

// Windows' and Linux's windows need no menu bar of their own
func (d *desktop) systemMenus() {}
