package openbrowser

import (
	"context"
	"errors"
	"testing"
)

func TestCommand(t *testing.T) {
	tests := []struct {
		name     string
		goos     string
		display  bool
		wayland  bool
		wantName string
		wantArgs []string
		wantOK   bool
	}{
		{name: "darwin", goos: "darwin", wantName: "open", wantOK: true},
		{name: "windows", goos: "windows", wantName: "rundll32", wantArgs: []string{"url.dll,FileProtocolHandler"}, wantOK: true},
		{name: "linux x11", goos: "linux", display: true, wantName: "xdg-open", wantOK: true},
		{name: "linux wayland", goos: "linux", wayland: true, wantName: "xdg-open", wantOK: true},
		{name: "linux headless", goos: "linux", wantOK: false},
		{name: "unsupported", goos: "freebsd", wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string {
				switch k {
				case "DISPLAY":
					if tc.display {
						return ":0"
					}
				case "WAYLAND_DISPLAY":
					if tc.wayland {
						return "wayland-0"
					}
				}
				return ""
			}
			name, args, ok := command(tc.goos, getenv)
			if ok != tc.wantOK || name != tc.wantName {
				t.Fatalf("command() = %q, %v, %v; want %q, %v, %v", name, args, ok, tc.wantName, tc.wantArgs, tc.wantOK)
			}
			if tc.wantArgs != nil {
				if len(args) != len(tc.wantArgs) || args[0] != tc.wantArgs[0] {
					t.Fatalf("args = %v; want %v", args, tc.wantArgs)
				}
			}
		})
	}
}

func TestLocalURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{":8080", "http://127.0.0.1:8080"},
		{"127.0.0.1:8080", "http://127.0.0.1:8080"},
		{"0.0.0.0:8080", "http://127.0.0.1:8080"},
		{"[::]:8080", "http://127.0.0.1:8080"},
		{"192.168.1.5:8080", "http://192.168.1.5:8080"},
	}
	for _, tc := range tests {
		if got := LocalURL(tc.in); got != tc.want {
			t.Errorf("LocalURL(%q) = %q; want %q", tc.in, got, tc.want)
		}
	}
}

func TestOpenDispatchesCommand(t *testing.T) {
	var gotName string
	var gotArgs []string
	run := func(_ context.Context, name string, args ...string) error {
		gotName, gotArgs = name, args
		return nil
	}
	getenv := func(k string) string {
		if k == "DISPLAY" {
			return ":0"
		}
		return ""
	}
	if err := open(context.Background(), "http://127.0.0.1:8080", "linux", getenv, run); err != nil {
		t.Fatal(err)
	}
	if gotName != "xdg-open" || len(gotArgs) != 1 || gotArgs[0] != "http://127.0.0.1:8080" {
		t.Fatalf("opened %q %v; want xdg-open [url]", gotName, gotArgs)
	}
}

func TestOpenHeadlessReturnsErrNoDisplay(t *testing.T) {
	getenv := func(string) string { return "" }
	err := open(context.Background(), "http://127.0.0.1:8080", "linux", getenv, func(context.Context, string, ...string) error {
		t.Fatal("must not run on headless host")
		return nil
	})
	if !errors.Is(err, ErrNoDisplay) {
		t.Fatalf("got %v; want ErrNoDisplay", err)
	}
}
