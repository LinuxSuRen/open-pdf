package config

import "testing"

func TestOpenBrowserDefaultsOn(t *testing.T) {
	t.Setenv("OPEN_PDF_OPEN_BROWSER", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OpenBrowser {
		t.Fatal("OpenBrowser should default to true")
	}
}

func TestOpenBrowserCanBeDisabled(t *testing.T) {
	t.Setenv("OPEN_PDF_OPEN_BROWSER", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OpenBrowser {
		t.Fatal("OPEN_PDF_OPEN_BROWSER=false should disable OpenBrowser")
	}
}

func TestOpenBrowserInvalidValueKeepsDefault(t *testing.T) {
	t.Setenv("OPEN_PDF_OPEN_BROWSER", "not-a-bool")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OpenBrowser {
		t.Fatal("invalid value should fall back to the default (on)")
	}
}
