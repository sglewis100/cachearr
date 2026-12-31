// Cachearr finds, links and looks after media cached on debrid services.
package main

import (
	"cachearr/internal/timing"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/api"
	"cachearr/internal/appbackup"
	"cachearr/internal/arr"
	"cachearr/internal/auth"
	"cachearr/internal/bazarr"
	"cachearr/internal/channels"
	"cachearr/internal/db"
	"cachearr/internal/debrid"
	"cachearr/internal/decypharr"
	"cachearr/internal/events"
	"cachearr/internal/imports"
	"cachearr/internal/integrations"
	"cachearr/internal/jackett"
	"cachearr/internal/jobs"
	"cachearr/internal/library"
	"cachearr/internal/lists"
	"cachearr/internal/live"
	"cachearr/internal/mdblist"
	"cachearr/internal/mediaserver"
	"cachearr/internal/notify"
	"cachearr/internal/nzbhydra"
	"cachearr/internal/omdb"
	"cachearr/internal/prowlarr"
	"cachearr/internal/ratssearch"
	"cachearr/internal/rdtclient"
	"cachearr/internal/requests"
	"cachearr/internal/secret"
	"cachearr/internal/servarr"
	"cachearr/internal/silo"
	"cachearr/internal/sportarr"
	"cachearr/internal/storage"
	"cachearr/internal/tmdb"
	"cachearr/internal/trackers"
	"cachearr/internal/tvdb"
	"cachearr/internal/tvmaze"
	"cachearr/internal/viewing"
	"cachearr/web"
)

// A build can set its own version. Otherwise it's the one in version.txt.
var version string

//go:embed version.txt
var numbered string

func init() {
	if version == "" {
		version = strings.TrimSpace(numbered)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	addr := env("CACHEARR_ADDR", ":8484")
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck(addr))
		case "version":
			fmt.Println(version)
			return
		case "setup-code":
			b, err := os.ReadFile(filepath.Join(env("CACHEARR_DATA", "/data"), setupFile))
			if err != nil {
				fmt.Fprintln(os.Stderr, "Cachearr doesn't need a setup code: it has an admin already, or hasn't started yet.")
				os.Exit(1)
			}
			fmt.Println(strings.TrimSpace(string(b)))
			return
		case "unlock":
			if len(os.Args) == 3 {
				os.Exit(account(os.Args[2], (*auth.Service).Unlock, "%s can try to sign in again now.\n"))
			}
			fallthrough
		case "reset-two-factor":
			if len(os.Args) == 3 {
				os.Exit(account(os.Args[2], (*auth.Service).ResetTwoFactor, "Two-step sign-in is off for %s. Their password still works.\n"))
			}
			fallthrough
		default:
			fmt.Fprintln(os.Stderr, "usage: cachearr [healthcheck | version | setup-code | unlock <username> | reset-two-factor <username>]")
			os.Exit(2)
		}
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		again, err := run(ctx, log, addr, env("CACHEARR_DATA", "/data"))
		if err != nil {
			log.Error("Cachearr stopped", "error", err)
			os.Exit(1)
		}
		if !again || ctx.Err() != nil {
			return
		}
		log.Info("starting again")
	}
}

const setupFile = "setup.code"

// setupCode is what someone has to enter to create the first admin, so a stranger who finds the page can't.
// It stays the same until there is one.
func setupCode(ctx context.Context, users *auth.Service, data string) (string, error) {
	path := filepath.Join(data, setupFile)
	need, err := users.SetupRequired(ctx)
	if err != nil {
		return "", err
	}
	if !need {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return "", nil
	}
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) == 9 {
		return strings.TrimSpace(string(b)), nil
	}
	t := rand.Text()
	code := t[:4] + "-" + t[4:8]
	return code, os.WriteFile(path, []byte(code+"\n"), 0o600)
}

// account changes something about a user from the command line, for people who can't sign in.
func account(username string, do func(*auth.Service, context.Context, string) error, said string) int {
	path := filepath.Join(env("CACHEARR_DATA", "/data"), "cachearr.db")
	if _, err := os.Stat(path); err != nil {
		fmt.Fprintln(os.Stderr, "no Cachearr database at", path)
		return 1
	}
	ctx := context.Background()
	d, err := db.Open(ctx, path)
	if err == nil {
		defer d.Close()
		err = do(auth.New(d, nil), ctx, username)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf(said, username)
	return 0
}

func healthcheck(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	c := http.Client{Timeout: 5 * time.Second}
	res, err := c.Get("http://127.0.0.1:" + port + "/api/health")
	if err != nil {
		return 1
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// run returns true if Cachearr has to start again, with a restored backup.
func run(ctx context.Context, log *slog.Logger, addr, data string) (again bool, _ error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := os.MkdirAll(data, 0o700); err != nil {
		return false, fmt.Errorf("data folder: %w", err)
	}
	restored, err := appbackup.Apply(data)
	if err != nil {
		return false, fmt.Errorf("restore the backup: %w", err)
	}
	d, err := db.Open(ctx, filepath.Join(data, "cachearr.db"))
	if err != nil {
		return false, err
	}
	defer d.Close()
	box, err := secret.LoadOrCreate(filepath.Join(data, "secret.key"), func() (bool, error) {
		a, err1 := integrations.HasSecrets(ctx, d)
		b, err2 := auth.HasSecrets(ctx, d)
		c, err3 := notify.HasSecrets(ctx, d)
		e, err4 := appbackup.HasSecrets(ctx, d)
		f, err5 := viewing.HasSecrets(ctx, d)
		return !a && !b && !c && !e && !f, errors.Join(err1, err2, err3, err4, err5)
	})
	if err != nil {
		return false, err
	}
	if restored != nil {
		log.Info("the backup is restored", "made", restored.At.UTC())
		if err := events.Add(ctx, d, restored.By, "app_backup.restored", "", restored.At.UTC().Format(time.RFC3339)); err != nil {
			return false, err
		}
	}
	// For development only: "torbox=http://127.0.0.1:9000,..." points services at a fake server.
	fakes := map[string]string{}
	for _, p := range strings.Split(os.Getenv("CACHEARR_DEV_SERVICES"), ",") {
		if k, v, ok := strings.Cut(p, "="); ok {
			fakes[k] = v
			log.Warn("using a development address", "service", k, "address", v)
		}
	}
	reg := adapter.NewRegistry()
	debrid.Register(reg, fakes)
	debrid.RegisterMount(reg, fakes)
	tmdb.Register(reg, fakes["tmdb"])
	omdb.Register(reg, fakes["omdb"])
	mdblist.Register(reg, fakes["mdblist"])
	tvdb.Register(reg, fakes["tvdb"])
	prowlarr.Register(reg)
	jackett.Register(reg)
	bazarr.Register(reg)
	servarr.Register(reg)
	storage.Register(reg, data)
	nzbhydra.Register(reg)
	ratssearch.Register(reg)
	decypharr.Register(reg)
	silo.Register(reg)
	rdtclient.Register(reg)
	mediaserver.Register(reg)
	channels.Register(reg)
	own := adapter.NewRegistry()
	channels.Own(own)
	hub := live.New()
	queue := jobs.New(d, log)
	queue.Timeout = 8 * time.Minute // a search waits for indexers, the debrid service and the mount
	users := auth.New(d, box)
	services := integrations.New(d, box, reg, queue, hub)
	times, err := timing.New(ctx, d)
	if err != nil {
		return false, fmt.Errorf("timing: %w", err)
	}
	services.Timing = times
	times.Changed = func() { queue.Retime(); hub.Publish("tasks") }
	movies := library.New(d, services, queue, hub, log, filepath.Join(data, "art"))
	imitation := arr.New(d, box, movies, hub, log, func(ctx context.Context) (bool, error) {
		list, err := services.Ready(ctx, adapter.Subtitles)
		return len(list) > 0, err
	})
	incoming := imports.New(d, services, movies, hub, log)
	copies := appbackup.New(d, box, services, hub, log, data, version)
	var restart atomic.Bool
	if err := copies.Settle(ctx); err != nil {
		return false, err
	}
	copies.Restart = func() { restart.Store(true); cancel() }
	watched := viewing.New(d, box, trackers.NewRegistry(fakes), services, users, queue, hub, log)
	asked := requests.New(d, movies, hub)
	charts := lists.New(d, services, movies, asked, queue, hub, log)
	charts.Own = watched.Lister
	movies.Timing, watched.Timing = times, times
	news := notify.New(d, box, own, services, users, hub, log)
	news.Timing = times
	if err := news.Adopt(ctx); err != nil {
		return false, fmt.Errorf("notification services: %w", err)
	}
	movies.Times = tvmaze.New(fakes["tvmaze"]).Times
	movies.Sportarr = sportarr.New(fakes["sportarr"])
	queue.Changed = func() { hub.Publish("tasks") }
	queue.Handle("maintenance", func(ctx context.Context, _ json.RawMessage) error {
		movies.Clips.Tidy()
		return errors.Join(news.Prune(ctx), users.PruneSessions(ctx), queue.Prune(ctx, 7*24*time.Hour))
	})
	// Older versions may have left one of these waiting.
	queue.Handle("previews", func(context.Context, json.RawMessage) error { movies.Clips.Tidy(); return nil })
	queue.Every(time.Hour, jobs.Job{Type: "maintenance", Key: "maintenance"})

	code, err := setupCode(ctx, users, data)
	if err != nil {
		return false, fmt.Errorf("setup code: %w", err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false, err
	}
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: (&api.Server{DB: d, Auth: users, Integrations: services, Library: movies, Requests: asked, Lists: charts, Timing: times, Notify: news, Viewing: watched, Imports: incoming, Copies: copies, Registry: reg, Hub: hub, Jobs: queue, Arr: imitation, Log: log, Web: web.Files(), Version: version, SetupCode: code, SetupDone: func() { os.Remove(filepath.Join(data, setupFile)) }}).Handler()}
	brought := make(chan struct{})
	go func() { defer close(brought); incoming.Run(ctx) }()
	copied := make(chan struct{})
	go func() { defer close(copied); copies.Run(ctx) }()
	told := make(chan struct{})
	go func() { defer close(told); news.Run(ctx) }()
	worked := make(chan error, 1)
	go func() { err := queue.Run(ctx, 5); cancel(); worked <- err }()
	served := make(chan error, 1)
	go func() { err := server.Serve(ln); cancel(); served <- err }()
	log.Info("Cachearr is ready", "address", ln.Addr().String(), "version", version)
	if code != "" {
		log.Info("open Cachearr in a browser and enter this setup code to create the admin", "code", code)
	}
	<-ctx.Done()
	log.Info("stopping")
	grace, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	shut := server.Shutdown(grace)
	err = <-served
	<-told
	<-brought
	<-copied
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return restart.Load(), errors.Join(err, shut, <-worked)
}
