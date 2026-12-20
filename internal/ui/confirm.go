package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	keyEscape = 0x1b
	keyCtrlC  = 0x03
	keyCtrlD  = 0x04
)

// confirm asks for a single key on a terminal (Enter saves, Esc/Ctrl-C
// cancels) and falls back to a line prompt when input is not a terminal.
func (p *prompter) confirm(label string) (bool, error) {
	prompt := p.marker() + " " + label
	fmt.Fprint(p.out, prompt)
	if file, ok := p.in.source.(*os.File); ok {
		fd := int(file.Fd())
		if old, err := getTermios(fd); err == nil {
			return p.confirmTerminal(fd, old)
		}
	}
	return p.confirmLine(prompt)
}

func (p *prompter) confirmLine(prompt string) (bool, error) {
	for {
		line, err := p.in.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(p.out)
				return false, nil
			}
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "", "y", "yes":
			fmt.Fprintln(p.out)
			return true, nil
		case "n", "no", "c", "cancel", "q", "quit", "esc", "escape",
			"\x1b", "\x03", "\x04":
			fmt.Fprintln(p.out)
			return false, nil
		default:
			fmt.Fprintln(p.out, "enter to save, or n to cancel")
			fmt.Fprint(p.out, prompt)
		}
	}
}

func (p *prompter) confirmTerminal(fd int, old *syscall.Termios) (bool, error) {
	raw := *old
	raw.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := setTermios(fd, &raw); err != nil {
		return false, fmt.Errorf("enable single-key confirmation: %w", err)
	}
	defer func() {
		_ = setTermios(fd, old)
	}()

	for {
		b, err := p.in.r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(p.out)
				return false, nil
			}
			return false, err
		}
		switch b {
		case '\r', '\n':
			fmt.Fprintln(p.out)
			return true, nil
		case keyEscape, keyCtrlC, keyCtrlD:
			fmt.Fprintln(p.out)
			return false, nil
		}
	}
}

func getTermios(fd int) (*syscall.Termios, error) {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		uintptr(fd),
		uintptr(syscall.TCGETS),
		uintptr(unsafe.Pointer(&termios)),
		0, 0, 0,
	)
	if errno != 0 {
		return nil, errno
	}
	return &termios, nil
}

func setTermios(fd int, termios *syscall.Termios) error {
	_, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		uintptr(fd),
		uintptr(syscall.TCSETS),
		uintptr(unsafe.Pointer(termios)),
		0, 0, 0,
	)
	if errno != 0 {
		return errno
	}
	return nil
}
