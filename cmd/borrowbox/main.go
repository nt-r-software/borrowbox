// Command borrowbox runs the BorrowBox web application.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // lets TZ work in minimal container images

	"borrowbox/internal/httpapi"
	"borrowbox/internal/lending"
	"borrowbox/internal/sqlite"
	"borrowbox/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	dbPath := flag.String("db", "borrowbox.db", "path to the SQLite database file")
	seed := flag.Bool("seed", true, "load fictional data if the database is empty")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, log, *addr, *dbPath, *seed); err != nil {
		log.Error("borrowbox stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, addr, dbPath string, seed bool) error {
	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	service := lending.NewService(store, time.Now)
	if seed {
		seeded, err := store.Seed(ctx, service.Today())
		if err != nil {
			return err
		}
		log.Info("sample data", "loaded", seeded)
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(service, web.Handler(), log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Info("listening", "url", "http://"+addr, "db", dbPath)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
