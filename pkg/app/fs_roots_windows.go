//go:build windows

package app

import "syscall"

var procGetLogicalDrives = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")

func listSystemRoots() []string {
	mask, _, _ := procGetLogicalDrives.Call()
	if mask == 0 {
		return nil
	}
	roots := make([]string, 0, 4)
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			roots = append(roots, string(rune('A'+i))+`:\`)
		}
	}
	return roots
}
