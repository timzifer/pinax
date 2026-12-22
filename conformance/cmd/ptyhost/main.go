//go:build linux

// Command ptyhost runs a program in a pseudoterminal with pinax as its
// terminal, and prints the final screen.
//
//	ptyhost [-cols 80] [-rows 25] [-keys file] [-o file] program args...
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/timzifer/pinax/policy"
	"github.com/timzifer/pinax/screen"
)

func ioctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

func open() (pty, tty *os.File, err error) {
	if pty, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0); err != nil {
		return nil, nil, err
	}
	var n, unlock int32
	if err = ioctl(pty, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		return nil, nil, err
	}
	if err = ioctl(pty, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		return nil, nil, err
	}
	tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	return pty, tty, err
}

func main() {
	cols := flag.Int("cols", 80, "columns")
	rows := flag.Int("rows", 25, "rows")
	keys := flag.String("keys", "", "file with input, one Go-quoted string on each line, sent when the output pauses")
	dump := flag.String("o", "", "file for the screens before each input, and the last one")
	flag.Parse()

	pty, tty, err := open()
	if err != nil {
		log.Fatal(err)
	}
	size := [4]uint16{uint16(*rows), uint16(*cols), uint16(*cols * 10), uint16(*rows * 20)}
	if err := ioctl(pty, syscall.TIOCSWINSZ, unsafe.Pointer(&size)); err != nil {
		log.Fatal(err)
	}

	p := policy.Default()
	p[policy.ScreenReport] = policy.Allow
	p[policy.TitleReport] = policy.Allow
	var replies []byte
	s := screen.New(screen.Options{
		Cols: *cols, Rows: *rows, CellWidth: 10, CellHeight: 20, Policy: p,
		Effect: func(e *screen.Effect) {
			if e.Kind == screen.Reply {
				replies = append(replies, e.Data...)
			}
		},
	})

	cmd := exec.Command(flag.Arg(0), flag.Args()[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	tty.Close()

	output := make(chan []byte)
	go func() {
		defer close(output)
		for {
			b := make([]byte, 32<<10)
			n, err := pty.Read(b)
			if err != nil {
				return
			}
			output <- b[:n]
		}
	}()
	var lines []string
	if *keys != "" {
		b, err := os.ReadFile(*keys)
		if err != nil {
			log.Fatal(err)
		}
		lines = strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	var screens strings.Builder
	for open := true; open; {
		pause := make(<-chan time.Time)
		if len(lines) > 0 {
			pause = time.After(300 * time.Millisecond)
		}
		select {
		case b, ok := <-output:
			open = ok
			s.Write(b)
			if len(replies) > 0 {
				pty.Write(replies)
				replies = replies[:0]
			}
		case <-pause:
			var in string
			if _, err := fmt.Sscanf(lines[0], "%q", &in); err != nil {
				log.Fatalf("%s: %v", lines[0], err)
			}
			fmt.Fprintf(&screens, "=== before %s\n%s", lines[0], s.Text())
			lines = lines[1:]
			io.WriteString(pty, in)
		}
	}
	screens.WriteString("=== end\n" + s.Text())
	if *dump != "" {
		if err := os.WriteFile(*dump, []byte(screens.String()), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	if err := cmd.Wait(); err != nil {
		log.Print(err)
	}
}
