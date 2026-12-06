//go:build !((darwin && arm64) || ((windows || linux) && amd64))

package main

import "log"

func main() {
	log.Fatal("swspike: software-rendering spike is supported on darwin/arm64, windows/amd64 and linux/amd64")
}
