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

	"example.com/myapp/internal/app"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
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
		env := config.NewEnv()
		settings := db.LoadMigrateConfig(env)
		if err := env.Err(); err != nil {
			return err
		}
		return db.Migrate(ctx, settings)
	case command == "health" && len(args) == 1:
		return health(ctx)
	case command == "admin" && len(args) == 3 && args[1] == "revoke-sessions":
		return revokeSessions(ctx, args[2])
	}
	fmt.Fprintln(os.Stderr, usage)
	return errors.New("unknown command")
}

func serve(ctx context.Context) error {
	env := config.NewEnv()
	settings, mailConfig := config.LoadConfig(env), mail.LoadConfig(env)
	authConfig, welcome, databaseURL := auth.LoadConfig(env), teams.LoadConfig(env), db.LoadConfig(env)
	if err := env.Err(); err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}

	database, err := db.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := database.CheckRole(ctx); err != nil {
		return err
	}
	if err := database.CheckSchema(ctx); err != nil {
		return err
	}
	queue, err := jobs.New(jobs.Deps{Database: database, Mail: mail.New(mailConfig), PublicURL: settings.PublicURL})
	if err != nil {
		return err
	}
	handler, err := app.NewHandler(settings, database, auth.New(settings, authConfig, welcome, database), queue)
	if err != nil {
		return err
	}
	// Jobs get their own context: a stop signal must not cut them off halfway.
	if err := queue.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start jobs: %w", err)
	}

	servers := []*http.Server{newServer(settings.Addr, handler)}
	if settings.MetricsAddr != "" {
		servers = append(servers, newServer(settings.MetricsAddr, promhttp.Handler()))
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

// health asks the running server. The container image has no curl.
func health(ctx context.Context) error {
	_, port, err := net.SplitHostPort(config.NewEnv().Optional("ADDR", ":8080"))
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
	env := config.NewEnv()
	databaseURL := db.LoadConfig(env)
	if err := env.Err(); err != nil {
		return err
	}
	database, err := db.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()
	var user users.Actor
	count, err := db.InCore(ctx, database, func(tx db.Tx) (int64, error) {
		user, err = users.Find(ctx, tx, idOrEmail)
		if err != nil {
			return 0, fmt.Errorf("find user: %w", err)
		}
		return auth.DeleteUserSessions(ctx, tx, user.UserID)
	})
	if err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	fmt.Printf("Ended %d sessions of %s.\n", count, user.UserID)
	return nil
}
