//go:build linux || darwin

package main

import (
	"path/filepath"
	"testing"
)

func TestFreeBytes(t *testing.T) {
	dir := t.TempDir()
	if _, ok := freeBytes(dir); !ok {
		t.Error("the room left in a directory that exists is not known")
	}
	if free, ok := freeBytes(filepath.Join(dir, "none")); ok {
		t.Errorf("a directory that does not exist has %d bytes free", free)
	}
}
