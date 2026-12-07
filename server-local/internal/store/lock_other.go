//go:build !unix

package store

import "os"

// lockFile is a no-op where flock is unavailable; Android and the desktop test
// hosts are unix.
func lockFile(path string) (*os.File, error) { return nil, nil }
