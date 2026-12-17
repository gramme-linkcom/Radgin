//go:build !windows

package radgix

// protect: elsewhere the file itself is the protection (0600 in a folder
// only the user can open).
func protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }
