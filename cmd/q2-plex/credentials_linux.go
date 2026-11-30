package main

import "syscall"

// Disable dumping before loading credentials so another card app running as
// the same user cannot inspect the Plex process's memory.
func protectCredentials() error {
	_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
