//go:build !windows

package app

func listSystemRoots() []string {
	return []string{"/"}
}
