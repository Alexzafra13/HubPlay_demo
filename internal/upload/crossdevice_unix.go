//go:build !windows

package upload

import "syscall"

const errNotSameDevice = syscall.EXDEV
