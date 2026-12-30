// Package openbrowser opens the system default browser for a local URL once
// the server is ready. On hosts without a graphical session it reports
// ErrNoDisplay so the caller can skip silently instead of failing startup.
package openbrowser

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"runtime"
)

// ErrNoDisplay means there is no graphical session to open a browser into.
var ErrNoDisplay = errors.New("no graphical display available")

// Open launches the system default browser for url. It returns ErrNoDisplay on
// a headless Linux host (no DISPLAY/WAYLAND_DISPLAY) or an unsupported OS.
func Open(ctx context.Context, url string) error {
	return open(ctx, url, runtime.GOOS, os.Getenv, runCommand)
}

// LocalURL maps a listen address such as ":8080", "127.0.0.1:8080" or
// "[::]:8080" to an http URL reachable on this machine.
func LocalURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// command picks the platform browser opener. ok is false for unsupported or
// headless environments.
func command(goos string, getenv func(string) string) (name string, args []string, ok bool) {
	switch goos {
	case "darwin":
		return "open", nil, true
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler"}, true
	case "linux":
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return "", nil, false
		}
		return "xdg-open", nil, true
	default:
		return "", nil, false
	}
}

func open(ctx context.Context, url, goos string, getenv func(string) string, run func(context.Context, string, ...string) error) error {
	name, args, ok := command(goos, getenv)
	if !ok {
		return ErrNoDisplay
	}
	return run(ctx, name, append(args, url)...)
}

func runCommand(ctx context.Context, name string, args ...string) error {
	// xdg-open/open return once the opener has been handed to the browser, so
	// Run is bounded by the caller's context. Failures are non-fatal upstream.
	return exec.CommandContext(ctx, name, args...).Run()
}
