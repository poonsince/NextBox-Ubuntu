//go:build !linux

package keyring

import "errors"

var ErrLocked = errors.New("Linux Secret Service is unavailable on this platform")

func Lookup(string, bool) ([]byte, error) { return nil, ErrLocked }
func Create() (string, []byte, error)     { return "", nil, ErrLocked }
