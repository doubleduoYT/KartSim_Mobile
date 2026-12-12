// Command kartsim-local runs the offline data service on a loopback port.
//
//	kartsim-local -data <dir> [-listen 127.0.0.1:0] [-web <client build dir>]
//	              [-web-zip <app.apk> [-web-zip-prefix assets/client/]]
//	              [-launch-key-stdin [-exit-on-stdin-close]] [-allow-origin <origin>]
//	              [-tracks tracks.local.json] [-levels levels.local.json]
//
// It refuses any listen address that is not loopback. With port 0 the OS
// picks a free port. Once listening it prints two stdout lines:
// "KARTSIM_LOCAL_ORIGIN=http://127.0.0.1:NNNNN" (legacy) and
// `KARTSIM_LOCAL_READY {"origin":"http://127.0.0.1:NNNNN","pid":P}`.
// With -launch-key-stdin the launcher writes a fresh per-launch key on stdin
// and verifies the health check's launchProof (docs/SRV-001 §4). Exit codes:
// 1 error, 3 save directory in use, 4 requested port in use.
// -tracks and -levels read game data from the user's own local copy
// (a JSON array of track IDs, a JSON array of cumulative exp thresholds);
// neither file is part of this repository.
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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
	"kartsim-mobile/server-local/internal/webfs"
)

type origins []string

func (o *origins) String() string     { return strings.Join(*o, ",") }
func (o *origins) Set(v string) error { *o = append(*o, v); return nil }

// exitSaveLocked tells the launcher that another instance already owns the
// save directory (it must not start a second writer or treat this as a crash).
const exitSaveLocked = 3

// exitPortInUse tells the launcher the requested port is taken; it may retry
// on another port but must never treat the existing listener as ours.
const exitPortInUse = 4

var errPortInUse = errors.New("requested port is already in use")

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "kartsim-local:", err)
		if errors.Is(err, store.ErrLocked) {
			os.Exit(exitSaveLocked)
		}
		if errors.Is(err, errPortInUse) {
			os.Exit(exitPortInUse)
		}
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:0", "loopback address to listen on")
	dataDir := flag.String("data", "", "directory for the save file (required)")
	webDir := flag.String("web", "", "optional built client directory to serve same-origin")
	webZip := flag.String("web-zip", "", "optional zip (e.g. this app's APK) holding the built client")
	webZipPrefix := flag.String("web-zip-prefix", "assets/client/", "directory of the client inside -web-zip")
	keyStdin := flag.Bool("launch-key-stdin", false, "read a base64url 32-byte launch key from the first stdin line")
	exitOnStdinClose := flag.Bool("exit-on-stdin-close", false, "shut down when the launcher closes its stdin pipe")
	tracksFile := flag.String("tracks", "", "optional JSON array of allowed track IDs")
	levelsFile := flag.String("levels", "", "optional JSON array of cumulative exp per level")
	var allowed origins
	flag.Var(&allowed, "allow-origin", "extra origin allowed to call the API (repeatable)")
	flag.Parse()

	if *exitOnStdinClose && !*keyStdin {
		return errors.New("-exit-on-stdin-close requires -launch-key-stdin")
	}
	if *dataDir == "" {
		return errors.New("-data is required")
	}
	if !api.IsLoopbackListen(*listen) {
		return fmt.Errorf("refusing non-loopback listen address %q", *listen)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	var launchKey []byte
	if *keyStdin {
		var err error
		if launchKey, err = readLaunchKey(os.Stdin); err != nil {
			return err
		}
	}

	st, err := store.Open(filepath.Join(*dataDir, "save.json"))
	if err != nil {
		return err
	}
	defer st.Close() // after Serve returns, i.e. after in-flight requests finished
	cfg := api.Config{AllowedOrigins: allowed, Rules: api.DefaultRules(), WebDir: *webDir, Logger: logger, LaunchKey: launchKey}
	if *webZip != "" {
		z, err := webfs.OpenZip(*webZip, *webZipPrefix)
		if err != nil {
			return err
		}
		defer z.Close()
		if *webDir != "" { // companion files beside the APK override or extend it
			cfg.Web = webfs.Layered(os.DirFS(*webDir), z)
		} else {
			cfg.Web = z
		}
		logger.Info("serving client from archive", "files", z.Len())
	}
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
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("%w: %s", errPortInUse, *listen)
	}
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
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(signals)
	defer cancel()
	if *exitOnStdinClose {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}
	ready, _ := json.Marshal(map[string]any{"origin": cfg.Origin, "pid": os.Getpid()})
	fmt.Printf("KARTSIM_LOCAL_ORIGIN=%s\nKARTSIM_LOCAL_READY %s\n", cfg.Origin, ready)
	logger.Info("kartsim-local started", "origin", cfg.Origin, "data", *dataDir)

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

// readLaunchKey reads one line from r: a base64url (unpadded) 32-byte key.
// It is never logged.
func readLaunchKey(r io.Reader) ([]byte, error) {
	line, err := bufio.NewReader(io.LimitReader(r, 128)).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return nil, errors.New("launch key: no line on stdin")
	}
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(line, "\r\n"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("launch key: want 32 bytes of unpadded base64url")
	}
	return key, nil
}
