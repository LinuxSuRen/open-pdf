package printing

import (
	"slices"
	"strings"
	"testing"
)

func TestCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, choices, defaults, mode, bindings string
	}{
		{"PPD", duplex, "sides=one-sided", "auto", "long short"},
		{"PPD short only", "Duplex/2-sided: None *DuplexTumble", "printer-type=16", "auto", "short"},
		{"sides", "sides/Sides: *one-sided two-sided-long-edge", "", "auto", "long"},
		{"simplex", "Duplex/2-sided: *None", "", "manual", ""},
		{"manual option", "ManualDuplex/Duplex: *Off DuplexTumble DuplexNoTumble", "", "manual", ""},
		{"manual label", "Duplex/Two-sided (Manual): *None DuplexTumble DuplexNoTumble", "printer-type=16", "manual", ""},
		{"manual choices", "Duplex/Two-sided: *None ManualDuplexTumble ManualDuplexNoTumble", "", "manual", ""},
		{"automatic and manual", duplex + "ManualDuplex/Manual: *Off On", "", "auto", "long short"},
		{"missing unit", duplex + "HPOption_Duplexer/Duplexer: *False True", "printer-type=16", "manual", ""},
		{"installed unit", duplex + "DuplexUnit/Duplex unit: NotInstalled *Installed", "", "auto", "long short"},
		{"no PPD", "", "sides-supported=one-sided,two-sided-short-edge,two-sided-long-edge", "auto", "long short"},
		{"explicit simplex", "", "sides-supported=one-sided", "manual", ""},
		{"limited queue", duplex, "sides-supported=one-sided,two-sided-short-edge", "auto", "short"},
		{"queue forces simplex", duplex, "sides-supported=one-sided", "manual", ""},
		{"simplex default", "", "sides=one-sided Duplex=None", "unknown", ""},
		{"queue flag", "", "printer-type=32784 sides=one-sided", "auto", "long"},
		{"default duplex", "", "sides=two-sided-short-edge", "auto", "short"},
		{"unrelated flags", "", "printer-type=12", "unknown", ""},
		{"malformed flags", "", "printer-type=xxx16", "unknown", ""},
		{"quoted metadata", "", `printer-info='Bob\'s sides=two-sided-long-edge printer-type=16 printer' printer-location="A sides-supported=two-sided-short-edge B"`, "unknown", ""},
		{"unknown device", "PageSize/Page Size: Letter *A4", "", "unknown", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := parsePrinter("Office", tc.choices, tc.defaults)
			if p.Duplex != tc.mode || !slices.Equal(p.Bindings, strings.Fields(tc.bindings)) {
				t.Errorf("got %s %v, want %s %s", p.Duplex, p.Bindings, tc.mode, tc.bindings)
			}
		})
	}
}

func TestFirstPassHints(t *testing.T) {
	const choices = "OutputBin/Output Bin: *FaceUp FaceDown\nOutputOrder/Output Order: Normal *Reverse\n"
	for _, tc := range []struct {
		choices, defaults, face, order string
	}{
		{choices, "", "up", "reverse"},
		{choices, "output-bin=face-down outputorder=normal", "down", "forward"},
		{"", "page-delivery-default=reverse-order-face-down", "down", "reverse"},
		{"", "page-delivery=same-order-face-up", "up", "forward"},
		{"OutputFace/Face: *FaceDown\nOutputOrder/Order: *Normal Reverse", "", "down", "forward"},
		{"OutputBin/Bin: *Tray1 FaceUp\nOutputOrder/Order: Normal Reverse", "", "", ""},
		{"", `printer-info='Laser outputorder=reverse FaceUp'`, "", ""},
	} {
		p := parsePrinter("Office", tc.choices, tc.defaults)
		if p.Face != tc.face || p.Order != tc.order {
			t.Errorf("face/order = %q/%q; want %q/%q", p.Face, p.Order, tc.face, tc.order)
		}
	}
}
