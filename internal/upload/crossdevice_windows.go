package upload

import "syscall"

// ERROR_NOT_SAME_DEVICE: MoveFileEx sin MOVEFILE_COPY_ALLOWED entre discos.
const errNotSameDevice = syscall.Errno(17)
