package artifactfs

import (
	"fmt"
	"os"
	"syscall"
)

func fileIdentity(f *os.File) string {
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	s := info.Sys().(*syscall.Stat_t)
	if s.Ino == 0 || s.Birthtimespec == (syscall.Timespec{}) {
		return ""
	}
	return fmt.Sprintf("%x:%x:%d:%d", s.Dev, s.Ino, s.Birthtimespec.Sec, s.Birthtimespec.Nsec)
}
