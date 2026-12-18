package hook

import (
	"os"
	"syscall"
)

func resumeTTY() (*os.File, error) {
	return os.OpenFile("/dev/tty", os.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
}
