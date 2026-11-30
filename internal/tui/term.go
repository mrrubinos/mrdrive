//go:build linux

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const (
	enterScreen = "\x1b[?1049h\x1b[?25l"
	leaveScreen = "\x1b[?25h\x1b[?1049l"
)

type terminal struct {
	file  *os.File
	saved syscall.Termios
}

func openTerminal() (*terminal, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open terminal: %w", err)
	}
	t := &terminal{file: f}
	if err := ioctl(f, syscall.TCGETS, unsafe.Pointer(&t.saved)); err != nil {
		return nil, errors.Join(fmt.Errorf("read terminal mode: %w", err), f.Close())
	}
	mode := t.saved
	mode.Iflag &^= syscall.IXON | syscall.ICRNL
	mode.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG | syscall.IEXTEN
	mode.Cc[syscall.VMIN] = 1
	mode.Cc[syscall.VTIME] = 0
	if err := ioctl(f, syscall.TCSETS, unsafe.Pointer(&mode)); err != nil {
		return nil, errors.Join(fmt.Errorf("set terminal mode: %w", err), f.Close())
	}
	return t, nil
}

func (t *terminal) restore() error {
	var errs []error
	if err := ioctl(t.file, syscall.TCSETS, unsafe.Pointer(&t.saved)); err != nil {
		errs = append(errs, fmt.Errorf("restore terminal mode: %w", err))
	}
	if err := t.file.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close terminal: %w", err))
	}
	return errors.Join(errs...)
}

func (t *terminal) size() (width, height int, err error) {
	var ws struct{ rows, cols, xPixels, yPixels uint16 }
	if err := ioctl(t.file, syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0, fmt.Errorf("read terminal size: %w", err)
	}
	return int(ws.cols), int(ws.rows), nil
}

func (t *terminal) write(s string) error {
	if _, err := t.file.WriteString(s); err != nil {
		return fmt.Errorf("write terminal: %w", err)
	}
	return nil
}

func (t *terminal) readKeys(ctx context.Context, keys chan<- []key) error {
	interrupted := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() {
		interrupted <- t.file.SetReadDeadline(time.Now())
	})
	defer stop()
	buf := make([]byte, 64)
	for {
		n, err := t.file.Read(buf)
		if ctx.Err() != nil {
			var deadlineErr error
			if !stop() {
				deadlineErr = <-interrupted
			}
			return errors.Join(ctx.Err(), deadlineErr)
		}
		if err != nil {
			return fmt.Errorf("read terminal: %w", err)
		}
		select {
		case keys <- parseKeys(buf[:n]):
		case <-ctx.Done():
		}
	}
}

func ioctl(f *os.File, request uintptr, arg unsafe.Pointer) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	if err := conn.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(arg))
	}); err != nil {
		return err
	}
	if errno != 0 {
		return errno
	}
	return nil
}
