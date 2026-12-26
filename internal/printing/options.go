package printing

import (
	"strconv"
	"strings"
)

type duplexOptions struct {
	long, short, manual bool
}

func (d *duplexOptions) add(choice string) {
	switch choice {
	case "duplexnotumble", "two-sided-long-edge":
		d.long = true
	case "duplextumble", "two-sided-short-edge":
		d.short = true
	case "none", "simplex", "one-sided", "off", "false":
		d.manual = true
	default:
		if strings.Contains(choice, "manual") {
			d.manual = true
		}
	}
}

// parsePrinter combines the supported choices from lpoptions -l with the
// current queue settings. A selected simplex default alone says nothing
// about the printer's ability to duplex.
func parsePrinter(id, choices, defaults string) Printer {
	p := Printer{ID: id, Name: id, Duplex: "unknown"}
	var supported, selected duplexOptions
	var noUnit, duplexFlag bool
	for line := range strings.Lines(choices) {
		header, values, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, label, _ := strings.Cut(strings.ToLower(header), "/")
		key = strings.TrimSpace(key)
		duplex := key == "duplex" || key == "sides" || key == "sides-supported"
		if (duplex && strings.Contains(label, "manual")) || (strings.Contains(key, "duplex") && strings.Contains(key, "manual")) {
			supported.manual = true
			continue
		}
		for value := range strings.FieldsSeq(strings.ReplaceAll(values, ",", " ")) {
			choice, active := strings.CutPrefix(strings.ToLower(value), "*")
			if duplex {
				supported.add(choice)
			}
			if active {
				p.output(key, choice)
				noUnit = noUnit || missingDuplexer(key, choice)
			}
		}
	}
	for _, field := range optionFields(defaults) {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		key, value = strings.ToLower(key), strings.ToLower(strings.Trim(value, `"'`))
		switch key {
		case "sides-supported":
			var allowed duplexOptions
			for side := range strings.SplitSeq(value, ",") {
				allowed.add(strings.TrimSpace(side))
			}
			// When both sources list capabilities, only use bindings
			// supported by both the driver and the active queue.
			if supported == (duplexOptions{}) {
				supported = allowed
			} else if allowed != (duplexOptions{}) {
				supported.long = supported.long && allowed.long
				supported.short = supported.short && allowed.short
				supported.manual = supported.manual || allowed.manual
			}
		case "printer-type":
			flags, err := strconv.ParseUint(value, 0, 32)
			duplexFlag = err == nil && flags&0x10 != 0 // CUPS_PRINTER_DUPLEX
		case "duplex", "sides", "sides-default":
			selected.add(value)
		default:
			p.output(key, value)
			noUnit = noUnit || missingDuplexer(key, value)
		}
	}
	if noUnit {
		p.Duplex = "manual"
		return p
	}
	if !supported.long && !supported.short && !supported.manual {
		// On PPD-less queues prefer a specific advertised setting. The
		// CUPS duplex flag alone cannot establish short-edge support.
		supported.long = selected.long || (duplexFlag && !selected.short)
		supported.short = selected.short
	}
	if supported.long {
		p.Bindings = append(p.Bindings, "long")
	}
	if supported.short {
		p.Bindings = append(p.Bindings, "short")
	}
	if len(p.Bindings) != 0 {
		p.Duplex = "auto"
	} else if supported.manual {
		p.Duplex = "manual"
	}
	return p
}

// PPDs may list both duplex modes even with the optional unit uninstalled.
func missingDuplexer(key, value string) bool {
	if strings.HasSuffix(key, "duplexer") || strings.HasSuffix(key, "duplexunit") || key == "optionduplex" {
		switch value {
		case "false", "off", "none", "no", "notinstalled", "disabled":
			return true
		}
	}
	return false
}

// Only explicitly selected values describe the actual first pass. Don't
// infer output face or order from the printer model or available trays.
func (p *Printer) output(key, value string) {
	switch strings.TrimSuffix(key, "-default") {
	case "outputbin", "output-bin", "outputface", "output-face":
		switch value {
		case "faceup", "face-up":
			p.Face = "up"
		case "facedown", "face-down":
			p.Face = "down"
		}
	case "outputorder", "output-order":
		switch value {
		case "normal", "forward":
			p.Order = "forward"
		case "reverse":
			p.Order = "reverse"
		}
	case "page-delivery", "pagedelivery":
		switch value {
		case "same-order-face-up":
			p.Order, p.Face = "forward", "up"
		case "same-order-face-down":
			p.Order, p.Face = "forward", "down"
		case "reverse-order-face-up":
			p.Order, p.Face = "reverse", "up"
		case "reverse-order-face-down":
			p.Order, p.Face = "reverse", "down"
		}
	}
}

// lpoptions quotes descriptions containing spaces. Without respecting the
// quotes, part of a printer description could be mistaken for an option.
func optionFields(s string) []string {
	var fields []string
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if start < i {
				fields = append(fields, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) && quote == 0 {
		fields = append(fields, s[start:])
	}
	return fields
}
