//go:build linux || darwin

package main

import "syscall"

// freeBytes is the room left on the volume that holds dir. It is not known
// when ok is false.
func freeBytes(dir string) (free uint64, ok bool) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(dir, &disk); err != nil {
		return 0, false
	}
	return disk.Bavail * uint64(disk.Bsize), true
}
