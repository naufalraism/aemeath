package aemeath

import (
	"path/filepath"
	"strings"
	"syscall"
)

// hiddenOnDisk reports whether the file at root/rel is a dotfile, or lies in a
// dot-directory, under its real name. Windows also knows every file by an 8.3
// short name without the dot (.env is ENV~1, .git is GIT~1), so a request for
// /public/ENV~1 opened .env although no segment of its path starts with a dot.
// The opened path is turned back into its long names and checked again. When
// that is not possible the file is treated as hidden.
func hiddenOnDisk(root, rel string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return true
	}
	longRoot, err := longPath(absRoot)
	if err != nil {
		return true
	}
	longFile, err := longPath(filepath.Join(absRoot, rel))
	if err != nil {
		return true
	}
	r, err := filepath.Rel(longRoot, longFile)
	if err != nil || r == ".." || strings.HasPrefix(r, `..\`) {
		return true
	}
	return hidden(filepath.ToSlash(r))
}

// longPath returns p with every 8.3 short name replaced by its long name.
func longPath(p string) (string, error) {
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 260)
	for {
		n, err := syscall.GetLongPathName(in, &buf[0], uint32(len(buf)))
		if err != nil {
			return "", err
		}
		if int(n) <= len(buf) {
			return syscall.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n)
	}
}
