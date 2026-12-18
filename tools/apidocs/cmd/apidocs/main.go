// Command apidocs serves the documentation portal for the whole lab.
//
// One port, one place to look: the guide and the notes of every project,
// the Go API of every package, and an OpenAPI reference for the
// projects that have an HTTP surface.
//
// The OpenAPI document is generated from the Go source, so it cannot
// drift from the code it describes.
//
// Usage:
//
//	apidocs [-root DIR] [-addr HOST:PORT]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/apidocs/internal/portal"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "apidocs:", err)
		os.Exit(1)
	}
}

// run starts the server and blocks until it is stopped.
func run(args []string) error {
	root := flag.String("root", ".", "the lab root directory")
	addr := flag.String("addr", "localhost:8080", "the address to listen on")
	flag.Parse()

	reg, err := portal.Load(*root)
	if err != nil {
		return err
	}

	server, err := portal.NewServer(reg)
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// The signal context makes Ctrl-C a graceful stop: the server
	// finishes the request in flight before it closes.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		fmt.Fprintf(os.Stderr, "apidocs: serving %d projects on http://%s\n", len(reg.Projects), *addr)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, "apidocs: shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	}
}
