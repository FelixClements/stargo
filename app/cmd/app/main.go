// Command app is the server and its tools.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"example.com/myapp/internal/api"
	"example.com/myapp/internal/auth"
	"example.com/myapp/internal/jobs"
	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
	"example.com/myapp/web"
)

const usage = `Usage: app <command>

  serve                          Run the server
  migrate                        Bring the database up to date
  health                         Exit with 0 when the server is ready
  admin revoke-sessions <user>   Sign a user out everywhere (user ID or email address)`

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if runAsService() {
		return
	}
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	switch {
	case command == "serve" && len(args) == 1:
		return serve(ctx)
	case command == "migrate" && len(args) == 1:
		env := platform.NewEnv()
		config := store.LoadConfig(env)
		if err := env.Err(); err != nil {
			return err
		}
		return store.Migrate(ctx, config)
	case command == "health" && len(args) == 1:
		return health(ctx)
	case command == "admin" && len(args) == 3 && args[1] == "revoke-sessions":
		return revokeSessions(ctx, args[2])
	}
	fmt.Fprintln(os.Stderr, usage)
	return errors.New("unknown command")
}

func serve(ctx context.Context) error {
	env := platform.NewEnv()
	config, authConfig, dbConfig := platform.LoadConfig(env), auth.LoadConfig(env), store.LoadConfig(env)
	if err := env.Err(); err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}

	db, err := store.Open(ctx, dbConfig.URL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.CheckSchema(ctx); err != nil {
		return err
	}
	queue, err := jobs.New(jobs.Deps{Store: db, Mail: platform.NewMailer(config.Mail), PublicURL: config.PublicURL})
	if err != nil {
		return err
	}
	handler, err := newHandler(config, db, auth.New(config, authConfig, db), queue)
	if err != nil {
		return err
	}
	// Jobs get their own context: a stop signal must not cut them off halfway.
	if err := queue.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start jobs: %w", err)
	}

	servers := []*http.Server{newServer(config.Addr, handler)}
	if config.MetricsAddr != "" {
		servers = append(servers, newServer(config.MetricsAddr, promhttp.Handler()))
	}
	failed := make(chan error, len(servers))
	for _, server := range servers {
		go func() { failed <- server.ListenAndServe() }()
		slog.Info("listening", "addr", server.Addr)
	}

	var stopped error
	select {
	case stopped = <-failed:
	case <-ctx.Done():
		slog.Info("stopping: finishing open requests and jobs")
	}
	// compose.yaml, systemd and the Windows service all wait 30 seconds.
	ending, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	for _, server := range servers {
		stopped = errors.Join(stopped, server.Shutdown(ending))
	}
	return errors.Join(stopped, queue.Stop(ending))
}

func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute,
	}
}

// newHandler puts all routes together.
func newHandler(config platform.Config, db *store.Store, signIn *auth.Auth, queue *jobs.Queue) (http.Handler, error) {
	apiHandler, err := api.NewHandler(&api.Server{Store: db, Jobs: queue}, signIn.Identify)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", apiHandler)
	mux.Handle("/auth/", signIn.Routes())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			slog.WarnContext(ctx, "not ready", "error", err)
			http.Error(w, "database not reachable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", web.Handler())

	sameSite := http.NewCrossOriginProtection()
	if err := sameSite.AddTrustedOrigin(config.PublicURL); err != nil {
		return nil, fmt.Errorf("PUBLIC_URL: %w", err)
	}
	sameSite.SetDenyHandler(http.HandlerFunc(api.RefuseCrossSite))
	return platform.Observe(config.TrustedProxies, platform.SecurityHeaders(config.Secure(), sameSite.Handler(mux))), nil
}

// health asks the running server. The container image has no curl.
func health(ctx context.Context) error {
	_, port, err := net.SplitHostPort(platform.NewEnv().Optional("ADDR", ":8080"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/readyz", nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("server answered %d", response.StatusCode)
	}
	return nil
}

func revokeSessions(ctx context.Context, idOrEmail string) error {
	env := platform.NewEnv()
	config := store.LoadConfig(env)
	if err := env.Err(); err != nil {
		return err
	}
	db, err := store.Open(ctx, config.URL)
	if err != nil {
		return err
	}
	defer db.Close()
	user, err := db.FindUser(ctx, idOrEmail)
	if err != nil {
		return fmt.Errorf("find user: %w", err)
	}
	count, err := db.DeleteUserSessions(ctx, user.UserID)
	if err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	fmt.Printf("Ended %d sessions of %s.\n", count, user.UserID)
	return nil
}
