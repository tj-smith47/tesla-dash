//go:build !linux && !darwin

package main

// freeBytes does not know the room left on this system.
func freeBytes(string) (free uint64, ok bool) { return 0, false }
