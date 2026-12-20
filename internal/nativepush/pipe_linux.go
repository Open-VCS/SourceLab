//go:build linux

package nativepush

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func openPipe(path string) (*os.File, error) {
	if err := unix.Mkfifo(path, 0600); err != nil {
		return nil, err
	}
	// Keep a writer open so a momentary absence of helpers never causes EOF.
	// Nonblocking descriptors allow Close to interrupt the read on shutdown.
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	raw, err := f.SyscallConn()
	if err == nil {
		var verified error
		err = raw.Control(func(fd uintptr) { verified = verifyPipe(int(fd)) })
		if err == nil {
			err = verified
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func writeFrame(path string, b []byte) error {
	fd, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err = verifyPipe(fd); err != nil {
		return err
	}
	// One write, below POSIX PIPE_BUF. A full pipe fails immediately rather
	// than stalling the official post hook or writing a partial frame.
	n, err := unix.Write(fd, b)
	if err == nil && n != len(b) {
		return errors.New("short native push frame")
	}
	return err
}

func verifyPipe(fd int) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFIFO || st.Mode&0777 != 0600 || st.Uid != uint32(os.Geteuid()) {
		return errors.New("not a private native push FIFO")
	}
	return nil
}
