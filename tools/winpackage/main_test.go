package main

import (
	"slices"
	"testing"
)

func TestSplitFiles(t *testing.T) {
	got := splitFiles(" a.exe, b.zip ,,c.tar.gz ")
	want := []string{"a.exe", "b.zip", "c.tar.gz"}
	if !slices.Equal(got, want) {
		t.Fatalf("splitFiles = %q, want %q", got, want)
	}
	if got := splitFiles(""); len(got) != 0 {
		t.Fatalf("splitFiles empty = %q", got)
	}
}
