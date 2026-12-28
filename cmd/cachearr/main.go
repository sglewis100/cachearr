// Cachearr finds, links and looks after media cached on debrid services.
package main

import (
	"context"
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
	"syscall"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/api"
	"cachearr/internal/arr"
	"cachearr/internal/auth"
	"cachearr/internal/bazarr"
	"cachearr/internal/channels"
	"cachearr/internal/db"
	"cachearr/internal/debrid"
	"cachearr/internal/decypharr"
	"cachearr/internal/imports"
	"cachearr/internal/integrations"
	"cachearr/internal/jackett"
	"cachearr/internal/jobs"
	"cachearr/internal/library"
	"cachearr/internal/live"
	"cachearr/internal/mediaserver"
	"cachearr/internal/notify"
	"cachearr/internal/nzbhydra"
	"cachearr/internal/prowlarr"
	"cachearr/internal/ratssearch"
	"cachearr/internal/rdtclient"
	"cachearr/internal/requests"
	"cachearr/internal/secret"
	"cachearr/internal/servarr"
	"cachearr/internal/silo"
	"cachearr/internal/tmdb"
	"cachearr/internal/tvmaze"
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
		case "reset-two-factor":
			if len(os.Args) == 3 {
				os.Exit(resetTwoFactor(os.Args[2]))
			}
			fallthrough
		default:
			fmt.Fprintln(os.Stderr, "usage: cachearr [healthcheck | version | reset-two-factor <username>]")
			os.Exit(2)
		}
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log, addr, env("CACHEARR_DATA", "/data")); err != nil {
		log.Error("Cachearr stopped", "error", err)
		os.Exit(1)
	}
}

// resetTwoFactor is the way back in when the only admin has lost their device and recovery keys.
func resetTwoFactor(username string) int {
	path := filepath.Join(env("CACHEARR_DATA", "/data"), "cachearr.db")
	if _, err := os.Stat(path); err != nil {
		fmt.Fprintln(os.Stderr, "no Cachearr database at", path)
		return 1
	}
	ctx := context.Background()
	d, err := db.Open(ctx, path)
	if err == nil {
		defer d.Close()
		err = auth.New(d, nil).ResetTwoFactor(ctx, username)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("Two-step sign-in is off for", username+". Their password still works.")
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

func run(ctx context.Context, log *slog.Logger, addr, data string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := os.MkdirAll(data, 0o700); err != nil {
		return fmt.Errorf("data folder: %w", err)
	}
	d, err := db.Open(ctx, filepath.Join(data, "cachearr.db"))
	if err != nil {
		return err
	}
	defer d.Close()
	box, err := secret.LoadOrCreate(filepath.Join(data, "secret.key"), func() (bool, error) {
		a, err1 := integrations.HasSecrets(ctx, d)
		b, err2 := auth.HasSecrets(ctx, d)
		c, err3 := notify.HasSecrets(ctx, d)
		return !a && !b && !c, errors.Join(err1, err2, err3)
	})
	if err != nil {
		return err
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
	prowlarr.Register(reg)
	jackett.Register(reg)
	bazarr.Register(reg)
	servarr.Register(reg)
	nzbhydra.Register(reg)
	ratssearch.Register(reg)
	decypharr.Register(reg)
	silo.Register(reg)
	rdtclient.Register(reg)
	mediaserver.Register(reg)
	channels.Register(reg, fakes)
	hub := live.New()
	queue := jobs.New(d, log)
	queue.Timeout = 8 * time.Minute // a search waits for indexers, the debrid service and the mount
	users := auth.New(d, box)
	services := integrations.New(d, box, reg, queue, hub)
	movies := library.New(d, services, queue, hub, log, filepath.Join(data, "art"))
	imitation := arr.New(d, box, movies, hub, log, func(ctx context.Context) (bool, error) {
		list, err := services.Ready(ctx, adapter.Subtitles)
		return len(list) > 0, err
	})
	incoming := imports.New(d, services, movies, hub, log)
	news := notify.New(d, box, reg, services, users, hub, log)
	movies.Times = tvmaze.New(fakes["tvmaze"]).Times
	queue.Handle("maintenance", func(ctx context.Context, _ json.RawMessage) error {
		return errors.Join(news.Prune(ctx), users.PruneSessions(ctx), queue.Prune(ctx, 7*24*time.Hour))
	})
	queue.Handle("previews", func(context.Context, json.RawMessage) error { movies.Clips.Tidy(); return nil })
	queue.Every(time.Hour, jobs.Job{Type: "previews", Key: "previews"})
	queue.Every(6*time.Hour, jobs.Job{Type: "maintenance", Key: "maintenance"})

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: (&api.Server{DB: d, Auth: users, Integrations: services, Library: movies, Requests: requests.New(d, movies, hub), Notify: news, Imports: incoming, Registry: reg, Hub: hub, Arr: imitation, Log: log, Web: web.Files(), Version: version}).Handler()}
	brought := make(chan struct{})
	go func() { defer close(brought); incoming.Run(ctx) }()
	told := make(chan struct{})
	go func() { defer close(told); news.Run(ctx) }()
	worked := make(chan error, 1)
	go func() { err := queue.Run(ctx, 5); cancel(); worked <- err }()
	served := make(chan error, 1)
	go func() { err := server.Serve(ln); cancel(); served <- err }()
	log.Info("Cachearr is ready", "address", ln.Addr().String(), "version", version)
	<-ctx.Done()
	log.Info("stopping")
	grace, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	shut := server.Shutdown(grace)
	err = <-served
	<-told
	<-brought
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return errors.Join(err, shut, <-worked)
}
