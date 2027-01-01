// Package alerts tells the people who run the app that something is wrong, with an email or a message
// to a web address. An alert has no personal data: the details are in the log.
//
// An alert works without the database, because that can be what is broken. So what was sent already is
// only in memory: after a restart, the same alert can come again.
package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/mail"
)

const (
	// Failures is how many requests must fail within Within for an alert.
	Failures = 10
	Within   = 5 * time.Minute

	// A backup is made every day, and takes some time.
	backupAge = 26 * time.Hour

	// What a backup writes when it has no RESTIC_REPOSITORY.
	onlyHere = "ok, but only on this server"
)

type Config struct {
	// Email and URL are where alerts go. Both can be empty.
	Email, URL string
	// BackupStatus is a file in which each backup writes what went wrong, or something that begins with "ok".
	BackupStatus string
}

func LoadConfig(env *config.Env, mail mail.Config) Config {
	settings := Config{Email: env.Optional("ALERT_EMAIL", ""), URL: env.Optional("ALERT_URL", ""), BackupStatus: env.Optional("BACKUP_STATUS", "")}
	if _, err := netmail.ParseAddress(settings.Email); settings.Email != "" && (err != nil || mail.Host == "") {
		env.Fail("ALERT_EMAIL", "must be an email address, and needs SMTP_HOST")
	}
	if to, err := url.Parse(settings.URL); settings.URL != "" && (err != nil || to.Host == "" || to.Scheme != "https" && to.Scheme != "http") {
		env.Fail("ALERT_URL", "must look like https://chat.example.com/hooks/1")
	}
	return settings
}

type Alerts struct {
	config    Config
	mail      *mail.Mailer
	publicURL string
	started   time.Time

	mutex  sync.Mutex
	sent   map[string]time.Time
	failed []time.Time // the last ones, never more than Failures
}

func New(config Config, mail *mail.Mailer, publicURL string) *Alerts {
	return &Alerts{config: config, mail: mail, publicURL: publicURL, started: db.Now(), sent: map[string]time.Time{}}
}

// JobFailed is for a job that fails again and again.
func (a *Alerts) JobFailed(kind string, times int, isLast bool) {
	then := "The app goes on trying."
	if isLast {
		then = "The app stops trying."
	}
	a.raise("job "+kind+then, time.Hour, fmt.Sprintf("The job %s failed %d times. %s", kind, times, then))
}

// RequestFailed counts a request that failed because of the app itself.
func (a *Alerts) RequestFailed() {
	a.mutex.Lock()
	now := db.Now()
	a.failed = append(a.failed, now)
	a.failed = a.failed[max(0, len(a.failed)-Failures):]
	many := len(a.failed) == Failures && now.Sub(a.failed[0]) <= Within
	a.mutex.Unlock()
	if many {
		a.raise("requests", time.Hour, fmt.Sprintf("%d requests failed within %d minutes.", Failures, int(Within.Minutes())))
	}
}

// Watch looks at the backups until ctx ends. It begins after a minute, so an app that stops again
// and again does not send the same alert each time.
func (a *Alerts) Watch(ctx context.Context) {
	if a.config.Email == "" && a.config.URL == "" {
		slog.WarnContext(ctx, "nobody gets alerts: ALERT_EMAIL and ALERT_URL are not set")
	}
	warned := false
	for a.config.BackupStatus != "" {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
		status, problem := a.backup()
		if problem != "" {
			a.raise(problem, 24*time.Hour, problem)
		}
		if status == onlyHere && !warned {
			warned = true
			slog.WarnContext(ctx, "the backups are only on this server, and get lost together with it: RESTIC_REPOSITORY is not set")
		}
	}
}

// backup returns what the last backup wrote, and what somebody must know about it.
func (a *Alerts) backup() (status, problem string) {
	text, err := os.ReadFile(a.config.BackupStatus)
	if errors.Is(err, fs.ErrNotExist) {
		if db.Now().Sub(a.started) < time.Hour {
			return "", "" // the first one is still being made
		}
		return "", "There is no backup yet."
	}
	info, statErr := os.Stat(a.config.BackupStatus)
	if err := errors.Join(err, statErr); err != nil {
		slog.Error("backup status", "error", err)
		return "", "The app cannot see whether there are backups."
	}
	status = strings.TrimSpace(string(text))
	if !strings.HasPrefix(status, "ok") {
		return status, "The last backup failed: " + status
	}
	if db.Now().Sub(info.ModTime()) > backupAge {
		return status, "The last backup is of " + info.ModTime().UTC().Format("2 January 2006, 15:04") + " UTC. There must be one every day."
	}
	return status, ""
}

// raise sends an alert, unless the same one went out less than `every` ago.
func (a *Alerts) raise(about string, every time.Duration, text string) {
	a.mutex.Lock()
	now := db.Now()
	again := now.Sub(a.sent[about]) >= every
	if again {
		a.sent[about] = now
	}
	a.mutex.Unlock()
	if !again {
		return
	}
	slog.Error("alert", "cause", text)
	for _, send := range a.ways() {
		go func() {
			// Nobody waits for this, and a mail server can be away for a while.
			for _, wait := range []time.Duration{0, time.Minute, 10 * time.Minute} {
				time.Sleep(wait)
				err := send(context.Background(), text)
				if err == nil {
					return
				}
				slog.Error("alert not sent", "error", err)
			}
		}()
	}
}

// Test sends an alert now, to see whether the settings are right.
func (a *Alerts) Test(ctx context.Context) error {
	ways := a.ways()
	if len(ways) == 0 {
		return errors.New("ALERT_EMAIL and ALERT_URL are not set")
	}
	var problems []error
	for _, send := range ways {
		problems = append(problems, send(ctx, "This is a test. Alerts arrive here."))
	}
	return errors.Join(problems...)
}

func (a *Alerts) ways() []func(ctx context.Context, text string) error {
	var ways []func(context.Context, string) error
	if a.config.Email != "" {
		ways = append(ways, a.email)
	}
	if a.config.URL != "" {
		ways = append(ways, a.post)
	}
	return ways
}

func (a *Alerts) email(ctx context.Context, text string) error {
	return a.mail.Send(ctx, a.config.Email, mail.Message{
		Subject: mail.Line("Alert of " + a.publicURL), Text: []mail.Line{mail.Line(text), "The log of the app has the details."}, Link: "",
	})
}

// post sends what Slack, Mattermost, Google Chat and many others accept.
func (a *Alerts) post(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := json.Marshal(map[string]string{"text": a.publicURL + ": " + text})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.config.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("ALERT_URL cannot be used")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		// Without the address: it is often a secret, and this goes to the log.
		if problem, isURL := errors.AsType[*url.Error](err); isURL {
			err = problem.Err
		}
		return fmt.Errorf("ALERT_URL: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("ALERT_URL answered %d", response.StatusCode)
	}
	return nil
}
