package main

import "golang.org/x/sys/windows"

var procMonitorFromPoint = windows.NewLazySystemDLL("user32.dll").NewProc("MonitorFromPoint")

// onScreen: a monitor shows this point now. The saved place is in Wails'
// DIPs and Windows asks in pixels; at 100% they're the same, and scaled
// they differ by less than the margin this check needs.
func onScreen(x, y int) bool {
	const monitorDefaultToNull = 0
	point := uintptr(uint32(int32(x))) | uintptr(uint32(int32(y)))<<32 // POINT, by value
	m, _, _ := procMonitorFromPoint.Call(point, monitorDefaultToNull)
	return m != 0
}
