package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/BubbleBubbleIce/skillsend/webui"
)

// runUI starts the optional local browser interface. It binds to a loopback
// address only; there is intentionally no option to expose Skillberth to the
// network.
func runUI(args []string) error {
	fs := flag.NewFlagSet("skillsend ui", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:0", "loopback address to listen on")
	noOpen := fs.Bool("no-open", false, "print the URL without opening a browser")
	exitOnStdin := fs.Bool("exit-on-stdin-close", false, "exit when stdin closes (used by the desktop sidecar)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if err := validateLoopbackAddr(*addr); err != nil {
		return err
	}

	hub, suggestedHub, setupReason := resolveUIHub()
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	desktop := *exitOnStdin && runtime.GOOS == "darwin" && os.Getenv("SKILLBERTH_DESKTOP") != ""
	web := webui.NewWithSetup(hub, DefaultTargets(), webui.SetupOptions{
		Version:      version,
		Desktop:      desktop,
		SuggestedHub: suggestedHub,
		Reason:       setupReason,
		Save: func(path string) error {
			return SaveConfig(Config{Hub: path})
		},
	})
	server := &http.Server{Handler: web.Handler()}
	url := "http://" + listener.Addr().String()
	if hub == "" {
		fmt.Printf("\n  Skillberth UI  %s\n  Hub           not configured — finish setup in the window\n  Ctrl+C to stop\n\n", url)
	} else {
		fmt.Printf("\n  Skillberth UI  %s\n  Hub           %s\n  Ctrl+C to stop\n\n", url, hub)
	}
	if !*noOpen {
		go openBrowser(url)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	// When Tauri owns this process, its stdin pipe closes if the desktop shell
	// dies (including SIGTERM or a crash that bypasses the normal exit event).
	// That closes the last channel keeping an orphaned local UI server alive.
	var stdinClosed <-chan struct{}
	if *exitOnStdin {
		ch := make(chan struct{})
		stdinClosed = ch
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			close(ch)
		}()
	}
	shutdown := func() error {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-serveErr
	}
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		return shutdown()
	case <-stdinClosed:
		return shutdown()
	}
}

// resolveUIHub is the non-interactive config lookup used by the browser and
// desktop shells. The TUI's resolveHub may prompt in a terminal; a window
// should instead open a setup screen inside the UI.
func resolveUIHub() (hub, suggested, reason string) {
	cfg, found, err := LoadConfig()
	if err != nil {
		return "", defaultHubSuggestion(), "读取配置失败：" + err.Error()
	}
	if found {
		if fi, statErr := os.Stat(cfg.Hub); statErr == nil && fi.IsDir() {
			return cfg.Hub, "", ""
		}
		if cfg.Hub != "" {
			return "", cfg.Hub, "配置里的 Hub 目录不存在：" + cfg.Hub
		}
	}
	return "", defaultHubSuggestion(), ""
}

func defaultHubSuggestion() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "my_dev", "skills")
}

func validateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --addr %q: %w", addr, err)
	}
	if host == "" {
		return fmt.Errorf("--addr must name a loopback host (127.0.0.1, ::1, or localhost)")
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("--addr must be a loopback address; refusing to listen on %q", host)
	}
	return nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "skillsend ui: could not open the browser:", err)
	}
}
