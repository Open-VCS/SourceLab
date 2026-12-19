//go:build !linux

package nativepush

import "os"

func openPipe(string) (*os.File, error) { return nil, ErrUnsupported }
func writeFrame(string, []byte) error   { return ErrUnsupported }
