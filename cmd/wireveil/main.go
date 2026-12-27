package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"wireveil/internal/ca"
	"wireveil/internal/proxy"
	"wireveil/internal/store"
	"wireveil/internal/transaction"
	"wireveil/internal/tui"
)

func main() {
	addr := flag.String("addr", ":8080", "proxy listen address")
	caDir := flag.String("ca-dir", "~/.wireveil", "directory for the root CA")
	verbose := flag.Bool("verbose", false, "verbose logging")
	headless := flag.Bool("headless", false, "run without the TUI")
	flag.Parse()

	rootCA, err := ca.New(*caDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load CA: %v\n", err)
		os.Exit(1)
	}

	st := store.New(2000)
	txChan := make(chan *transaction.Transaction, 256)

	p := proxy.New(*addr, rootCA, st, txChan, *verbose)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if *headless {
		p.StdoutLogging = true
		fmt.Printf("WireVeil proxy listening on %s\n", *addr)
		fmt.Printf("Root CA: %s\n", rootCA.CertPath())

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sigCh
			cancel()
		}()

		if err := p.Start(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "proxy error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("WireVeil stopped")
		return
	}

	p.StdoutLogging = false
	go func() { _ = p.Start(ctx) }()

	model := tui.NewModel(p, st, txChan)
	prog := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tui error: %v\n", err)
		cancel()
		os.Exit(1)
	}
	cancel()
}
