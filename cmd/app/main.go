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
	"example.com/myapp/internal/core/alerts"
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/excel"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
)

const usage = `Usage: app <command>

  serve                          Run the server
  migrate                        Bring the database up to date
  migrate anyway                 The same, for going back to this version when the database may be too new for it
  health                         Exit with 0 when the server is ready
  alert                          Send an alert to see whether it arrives
  admin create <email address>   Print a link to make the account of an administrator
  admin grant <user>             Make a user administrator (user ID or email address)
  admin revoke <user>            Take that away again, also from the last administrator
  admin unblock <user>           Let a user who is blocked in again`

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
	case command == "migrate" && (len(args) == 1 || len(args) == 2 && args[1] == "anyway"):
		env := config.NewEnv()
		settings := db.LoadMigrateConfig(env)
		if err := env.Err(); err != nil {
			return err
		}
		return db.Migrate(ctx, settings, len(args) == 2)
	case command == "health" && len(args) == 1:
		return health(ctx)
	case command == "alert" && len(args) == 1:
		env := config.NewEnv()
		mailConfig, publicURL := mail.LoadConfig(env), config.LoadConfig(env).PublicURL
		settings := alerts.LoadConfig(env, mailConfig)
		if err := env.Err(); err != nil {
			return err
		}
		return alerts.New(settings, mail.New(mailConfig, publicURL), publicURL).Test(ctx)
	case command == "admin" && len(args) == 3 && args[1] == "create":
		return createAdministrator(ctx, args[2])
	case command == "admin" && len(args) == 3 && args[1] == "grant":
		return changeUser(ctx, args[2], users.FindForRights, func(tx db.Tx, user users.Person) (string, error) {
			return fmt.Sprintf("%s (%s) is administrator now.", user.Name, user.UserID), users.MakeAdministrator(ctx, tx, user.UserID)
		})
	case command == "admin" && len(args) == 3 && args[1] == "revoke":
		return changeUser(ctx, args[2], users.Find, func(tx db.Tx, user users.Person) (string, error) {
			return fmt.Sprintf("%s (%s) is not administrator any more, and must sign in again. If single sign-on still says that this person is administrator, the rights come back then. So change it there too.",
				user.Name, user.UserID), auth.RemoveAdministrator(ctx, tx, user.UserID)
		})
	case command == "admin" && len(args) == 3 && args[1] == "unblock":
		return changeUser(ctx, args[2], users.Find, func(tx db.Tx, user users.Person) (string, error) {
			return fmt.Sprintf("%s (%s) can sign in again.", user.Name, user.UserID), users.Unblock(ctx, tx, user.UserID)
		})
	}
	fmt.Fprintln(os.Stderr, usage)
	return errors.New("unknown command")
}

func serve(ctx context.Context) error {
	env := config.NewEnv()
	settings, mailConfig := config.LoadConfig(env), mail.LoadConfig(env)
	welcome, databaseURL := teams.LoadConfig(env), db.LoadConfig(env)
	authConfig, filesConfig, alertsConfig := auth.LoadConfig(env, welcome, mailConfig), files.LoadConfig(env), alerts.LoadConfig(env, mailConfig)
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
	if err := excel.CheckFolder(); err != nil {
		return err
	}
	store, err := files.Open(filesConfig, database)
	if err != nil {
		return err
	}
	mailer := mail.New(mailConfig, settings.PublicURL)
	alarm := alerts.New(alertsConfig, mailer, settings.PublicURL)
	queue, err := jobs.New(jobs.Deps{Database: database, Mail: mailer, Files: store, PublicURL: settings.PublicURL, Alerts: alarm})
	if err != nil {
		return err
	}
	handler, err := app.NewHandler(settings, database, auth.New(settings, authConfig, welcome, database, queue), welcome, queue, store, alarm)
	if err != nil {
		return err
	}
	// Jobs get their own context: a stop signal must not cut them off halfway.
	if err := queue.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start jobs: %w", err)
	}

	go alarm.Watch(ctx)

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
		// The log has the path of each request. Some sign-in services send people back with thousands of letters.
		MaxHeaderBytes: 16 << 10,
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

// changeUser does one thing with one user, and prints the result.
func changeUser(ctx context.Context, idOrEmail string, find func(context.Context, db.Tx, string) (users.Person, error), do func(tx db.Tx, user users.Person) (string, error)) error {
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
	result, err := db.InCore(ctx, database, func(tx db.Tx) (string, error) {
		if err := users.LockAccounts(ctx, tx); err != nil {
			return "", err
		}
		user, err := find(ctx, tx, idOrEmail)
		if err != nil {
			return "", fmt.Errorf("find user: %w", err)
		}
		return do(tx, user)
	})
	if err != nil {
		return err
	}
	fmt.Println(result)
	return nil
}

func createAdministrator(ctx context.Context, email string) error {
	env := config.NewEnv()
	settings, databaseURL := config.LoadConfig(env), db.LoadConfig(env)
	signIn := auth.LoadConfig(env, teams.LoadConfig(env), mail.LoadConfig(env))
	if err := env.Err(); err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}
	if !signIn.Email {
		return errors.New("this app has no accounts with a password (SIGN_IN is sso). Let the person sign in once, and then run: admin grant " + email)
	}
	database, err := db.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()
	link, err := auth.CreateAdministrator(ctx, database, settings.PublicURL, email)
	if err != nil {
		return err
	}
	fmt.Printf("Open this link within 24 hours to choose a password for %s. It gives all rights in the app, so show it to nobody else:\n%s\n", email, link)
	return nil
}
