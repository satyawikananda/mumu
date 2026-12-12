//go:build !darwin

package app

// startActivityMonitor is unavailable without AppKit. Watch and PiP still
// track MyGo pointer and input events, so the chrome can hide and return
// without a platform monitor.
func startActivityMonitor(uintptr, func(activityKind)) (func(), error) {
	return nil, nil
}
