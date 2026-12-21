//go:build !linux

package hook

import "os"

func resumeTTY(int) (*os.File, error) { return nil, os.ErrInvalid }
