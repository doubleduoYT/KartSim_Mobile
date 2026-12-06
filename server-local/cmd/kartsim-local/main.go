// Command kartsim-local runs the offline data service on a loopback port.
//
//	kartsim-local -data <dir> [-listen 127.0.0.1:0] [-web <client build dir>]
//	              [-allow-origin https://appassets.androidplatform.net]
//	              [-tracks tracks.local.json] [-levels levels.local.json]
//
// It refuses any listen address that is not loopback. With port 0 the OS
// picks a free port; the chosen origin is printed as the first stdout line
// ("KARTSIM_LOCAL_ORIGIN=http://127.0.0.1:NNNNN") so a host app can read it.
// -tracks and -levels read game data from the user's own local copy
// (a JSON array of track IDs, a JSON array of cumulative exp thresholds);
// neither file is part of this repository.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"kartsim-mobile/server-local/internal/api"
	"kartsim-mobile/server-local/internal/store"
)

type origins []string

func (o *origins) String() string     { return strings.Join(*o, ",") }
func (o *origins) Set(v string) error { *o = append(*o, v); return nil }

// exitSaveLocked tells the launcher that another instance already owns the
// save directory (it must not start a second writer or treat this as a crash).
const exitSaveLocked = 3

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "kartsim-local:", err)
		if errors.Is(err, store.ErrLocked) {
			os.Exit(exitSaveLocked)
		}
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:0", "loopback address to listen on")
	dataDir := flag.String("data", "", "directory for the save file (required)")
	webDir := flag.String("web", "", "optional built client directory to serve same-origin")
	tracksFile := flag.String("tracks", "", "optional JSON array of allowed track IDs")
	levelsFile := flag.String("levels", "", "optional JSON array of cumulative exp per level")
	var allowed origins
	flag.Var(&allowed, "allow-origin", "extra origin allowed to call the API (repeatable)")
	flag.Parse()

	if *dataDir == "" {
		return errors.New("-data is required")
	}
	if !api.IsLoopbackListen(*listen) {
		return fmt.Errorf("refusing non-loopback listen address %q", *listen)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	st, err := store.Open(filepath.Join(*dataDir, "save.json"))
	if err != nil {
		return err
	}
	defer st.Close() // after Serve returns, i.e. after in-flight requests finished
	cfg := api.Config{AllowedOrigins: allowed, Rules: api.DefaultRules(), WebDir: *webDir, Logger: logger}
	if *tracksFile != "" {
		var ids []string
		if err := readJSONFile(*tracksFile, &ids); err != nil {
			return err
		}
		cfg.Tracks = map[string]bool{}
		for _, id := range ids {
			cfg.Tracks[id] = true
		}
	}
	if *levelsFile != "" {
		if err := readJSONFile(*levelsFile, &cfg.Levels); err != nil {
			return err
		}
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	cfg.Origin = "http://" + ln.Addr().String()
	service, err := api.New(cfg, st)
	if err != nil {
		ln.Close()
		return err
	}
	server := &http.Server{Handler: service.Handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	fmt.Printf("KARTSIM_LOCAL_ORIGIN=%s\n", cfg.Origin)
	logger.Info("kartsim-local started", "origin", cfg.Origin, "data", *dataDir)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// Serve returns as soon as Shutdown begins; keep the save lock until
	// in-flight requests have finished so a successor never overlaps a write.
	<-drained
	return nil
}

func readJSONFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
