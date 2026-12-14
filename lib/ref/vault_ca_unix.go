//go:build !windows

package ref

import (
	"os"

	"golang.org/x/sys/unix"
)

func openCAFile(name string) (*os.File, error) {
	// Nonblocking, no-follow open makes a swapped FIFO or symlink harmless before fstat.
	fd, err := unix.Open(name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, invalidCAFile()
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || !validCAMetadata(&stat) {
		if err := unix.Close(fd); err != nil {
			return nil, invalidCAFile()
		}
		return nil, invalidCAFile()
	}
	return os.NewFile(uintptr(fd), "vault ca_file"), nil
}

func validCAMetadata(stat *unix.Stat_t) bool {
	return stat.Mode&unix.S_IFMT == unix.S_IFREG && stat.Mode&0o077 == 0 &&
		int64(stat.Uid) == int64(os.Getuid())
}
