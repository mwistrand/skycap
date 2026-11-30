//go:build unix

package artifactfs

import "syscall"

const nonblock = syscall.O_NONBLOCK
