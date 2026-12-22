//go:build !js

// Command viewer shows a recording in the browser. The page plays it itself:
// parser, screen and renderer run there as WebAssembly, and everyone who looks
// chooses the width.
//
//	go run ./examples/viewer [session.pinax]
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed index.html
var page []byte

//go:embed session.pinax
var sample []byte

func main() {
	addr := flag.String("addr", "localhost:8737", "address to listen on")
	out := flag.String("o", "", "write the page to this directory, for any web server, and stop")
	flag.Parse()
	if err := run(*addr, *out, flag.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "viewer:", err)
		os.Exit(1)
	}
}

func run(addr, out, name string) error {
	session := sample
	if name != "" {
		var err error
		if session, err = os.ReadFile(name); err != nil {
			return err
		}
	}
	dir := out
	if dir == "" {
		var err error
		if dir, err = os.MkdirTemp("", "pinax-viewer-"); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	wasm, err := filepath.Abs(filepath.Join(dir, "viewer.wasm"))
	if err != nil {
		return err
	}
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", wasm, "github.com/timzifer/pinax/examples/viewer")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("building the page: %w", err)
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	glue, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{"index.html": page, "session.pinax": session, "wasm_exec.js": glue} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	if out != "" {
		return nil
	}
	fmt.Printf("http://%s/\n", addr)
	return http.ListenAndServe(addr, http.FileServer(http.Dir(dir)))
}
