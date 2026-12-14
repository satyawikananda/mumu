//go:build windows

package main

import (
	"golang.org/x/sys/windows"
)

func showFatal(err error, logPath string) {
	text := err.Error()
	if logPath != "" {
		text += "\n\nLog: " + logPath
	}

	title, _ := windows.UTF16PtrFromString("Mumu")
	body, _ := windows.UTF16PtrFromString(text)
	_, _ = windows.MessageBox(0, body, title, windows.MB_OK|windows.MB_ICONERROR)
}
