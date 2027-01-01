// Command open-pdf runs the open-pdf HTTP service.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/linuxsuren/open-pdf/internal/buildinfo"
	"github.com/linuxsuren/open-pdf/internal/config"
	"github.com/linuxsuren/open-pdf/internal/httpapi"
	"github.com/linuxsuren/open-pdf/internal/listenport"
	"github.com/linuxsuren/open-pdf/internal/openbrowser"
)

func main() {
	// Subcommand style: `open-pdf version` (preferred over the flag below).
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Printf("open-pdf %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.Date)
		return
	}

	cli, err := parseFlags(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		os.Exit(2)
	}

	if cli.showVersion {
		fmt.Printf("open-pdf %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.Date)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if cli.addr != "" {
		cfg.Addr = cli.addr
	}
	if cli.openBrowserSet {
		cfg.OpenBrowser = cli.openBrowser
	}

	if cli.selfCheck {
		if err := selfCheckHealth(cfg.Addr); err != nil {
			fmt.Fprintf(os.Stderr, "self-check: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("self-check: ok")
		return
	}

	log := newLogger(cfg)
	slog.SetDefault(log)

	srv, err := httpapi.New(cfg, log)
	if err != nil {
		log.Error("init server", "err", err)
		os.Exit(1)
	}

	// Acquire the listener up front so port drift can pick a free port
	// before the server starts serving.
	listenRes, err := listenport.Listen(cfg.Addr, cfg.PortDrift)
	if err != nil {
		log.Error("监听失败", "addr", cfg.Addr, "err", err)
		os.Exit(1)
	}
	if listenRes.Drifted {
		log.Warn("配置端口被占用，已自动漂移",
			"configured", cfg.Addr,
			"addr", listenRes.Addr,
			"skipped", listenRes.Attempts)
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Info("open-pdf listening", "addr", listenRes.Addr, "version", buildinfo.Version)
		if err := httpSrv.Serve(listenRes.Listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	if cfg.OpenBrowser {
		go openBrowserWhenReady(log, openbrowser.LocalURL(listenRes.Addr))
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		log.Error("server error", "err", err)
		os.Exit(1)
	case <-sigCtx.Done():
	}

	log.Info("shutting down gracefully", "timeout", cfg.ShutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	log.Info("shutdown complete")
}

type cliOptions struct {
	showVersion    bool
	selfCheck      bool
	addr           string
	openBrowser    bool
	openBrowserSet bool
}

// parseFlags parses command-line options without applying environment-backed
// defaults. The open-browser flag is tracked separately so an omitted flag
// leaves OPEN_PDF_OPEN_BROWSER intact.
func parseFlags(args []string) (cliOptions, error) {
	var opts cliOptions
	fs := flag.NewFlagSet("open-pdf", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.BoolVar(&opts.showVersion, "version", false, "print version and exit")
	fs.BoolVar(&opts.selfCheck, "self-check", false, "probe GET /healthz on the configured address and exit (for container healthchecks)")
	fs.StringVar(&opts.addr, "addr", "", "listen address (overrides OPEN_PDF_ADDR)")
	fs.BoolVar(&opts.openBrowser, "open-browser", true, "automatically open the default browser after the server is ready (overrides OPEN_PDF_OPEN_BROWSER when set)")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "open-browser" {
			opts.openBrowserSet = true
		}
	})
	return opts, nil
}

func newLogger(cfg *config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if cfg.LogJSON {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

// openBrowserWhenReady waits briefly for the server to answer /healthz, then
// opens the system browser. Failures only log a warning: a missing browser or
// headless host must never stop the server.
func openBrowserWhenReady(log *slog.Logger, url string) {
	if !waitHealthy(url) {
		log.Warn("自动打开浏览器：服务未就绪，已跳过", "url", url)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := openbrowser.Open(ctx, url); err != nil {
		if errors.Is(err, openbrowser.ErrNoDisplay) {
			log.Debug("自动打开浏览器：无图形界面，已跳过")
			return
		}
		log.Warn("自动打开浏览器失败", "url", url, "err", err)
		return
	}
	log.Info("已打开浏览器", "url", url)
}

// waitHealthy polls the server's /healthz endpoint until it answers OK or a
// short deadline passes.
func waitHealthy(url string) bool {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, err := client.Get(url + "/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// selfCheckHealth performs a local health probe, usable from minimal
// container images without shell utilities.
func selfCheckHealth(addr string) error {
	host := addr
	if len(host) > 0 && host[0] == ':' {
		host = "127.0.0.1" + host
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + host + "/healthz")
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}
