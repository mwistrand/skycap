package artifactfs

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func fileIdentity(f *os.File) string {
	var stat unix.Statx_t
	const mask = unix.STATX_INO | unix.STATX_BTIME
	if err := unix.Statx(int(f.Fd()), "", unix.AT_EMPTY_PATH, mask, &stat); err != nil {
		return ""
	}
	if stat.Mask&mask != mask || stat.Ino == 0 || stat.Btime == (unix.StatxTimestamp{}) {
		return ""
	}
	return fmt.Sprintf("%x:%x:%x:%d:%d", stat.Dev_major, stat.Dev_minor, stat.Ino, stat.Btime.Sec, stat.Btime.Nsec)
}
