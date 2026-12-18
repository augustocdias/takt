//go:build !linux

package hook

import "os"

func resumeTTY() (*os.File, error) { return nil, os.ErrInvalid }
