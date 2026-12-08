//go:build !windows

package main

// showFatal keeps the terminal usable for development builds. A packaged
// macOS app launched from Finder has no terminal; its log holds the same text.
func showFatal(error, string) {}
