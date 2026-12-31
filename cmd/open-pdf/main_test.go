package main

import (
	"errors"
	"flag"
	"testing"
)

func TestParseFlagsOpenBrowser(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantValue bool
		wantSet   bool
	}{
		{name: "omitted", wantValue: true},
		{name: "enabled", args: []string{"-open-browser=true"}, wantValue: true, wantSet: true},
		{name: "disabled", args: []string{"--open-browser=false"}, wantValue: false, wantSet: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseFlags(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if got.openBrowser != tc.wantValue || got.openBrowserSet != tc.wantSet {
				t.Fatalf("parseFlags(%v) = openBrowser=%v, set=%v; want %v, %v", tc.args, got.openBrowser, got.openBrowserSet, tc.wantValue, tc.wantSet)
			}
		})
	}
}

func TestParseFlagsReturnsErrors(t *testing.T) {
	_, err := parseFlags([]string{"-unknown"})
	if err == nil {
		t.Fatal("parseFlags should reject unknown flags")
	}
	if errors.Is(err, flag.ErrHelp) {
		t.Fatal("unknown flag should not be treated as help")
	}
}
