//go:build !windows

package aemeath

// hiddenOnDisk is only needed on Windows, where a file also has an 8.3 short
// name (see static_windows.go). Elsewhere a file has one name, which hidden
// has already checked.
func hiddenOnDisk(root, rel string) bool { return false }
