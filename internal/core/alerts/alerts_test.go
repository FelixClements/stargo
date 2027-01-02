package alerts

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/mail"
)

// inbox is the other side of ALERT_URL, in a test where the clock runs as fast as it can.
type inbox struct {
	mutex sync.Mutex // the fast clock lets an alert wake up without waiting for the test
	got   []string
	isOff bool
}

func (box *inbox) turn(off bool) {
	box.mutex.Lock()
	defer box.mutex.Unlock()
	box.isOff = off
}

func (box *inbox) RoundTrip(r *http.Request) (*http.Response, error) {
	box.mutex.Lock()
	defer box.mutex.Unlock()
	if box.isOff {
		return nil, errors.New("off")
	}
	body, err := io.ReadAll(r.Body)
	box.got = append(box.got, string(body))
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, err
}

// started makes alerts that arrive in the inbox.
func started(t *testing.T, status string) (*Alerts, *inbox) {
	box := &inbox{}
	http.DefaultClient.Transport = box
	t.Cleanup(func() { http.DefaultClient.Transport = nil })
	return New(Config{Email: "", URL: "https://chat.example.com/secret", BackupStatus: status}, nil, "https://app.example.com"), box
}

func (box *inbox) want(t *testing.T, texts ...string) {
	t.Helper()
	synctest.Wait()
	box.mutex.Lock()
	defer box.mutex.Unlock()
	var want []string
	for _, text := range texts {
		want = append(want, `{"text":"https://app.example.com: `+text+`"}`)
	}
	if !slices.Equal(box.got, want) {
		t.Errorf("got alerts %q, want %q", box.got, want)
	}
	box.got = nil
}

func TestManyRequestsFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		alarm, box := started(t, "")
		// Ten in an hour and a half is no reason to wake somebody.
		for range 10 {
			alarm.RequestFailed()
			time.Sleep(9 * time.Minute)
		}
		box.want(t)
		// It counts the last five minutes, and not those from the first failure.
		alarm.RequestFailed()
		time.Sleep(4 * time.Minute)
		for range 5 {
			alarm.RequestFailed()
		}
		time.Sleep(2 * time.Minute)
		for range 4 {
			alarm.RequestFailed()
		}
		box.want(t)
		alarm.RequestFailed()
		box.want(t, "10 requests failed within 5 minutes.")
		// It goes on for an hour: one alert, and then one more.
		for range 61 {
			for range 20 {
				alarm.RequestFailed()
			}
			time.Sleep(time.Minute)
		}
		box.want(t, "10 requests failed within 5 minutes.")
	})
}

func TestJobFailsAgainAndAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		alarm, box := started(t, "")
		alarm.JobFailed("item_created", 10, false)
		alarm.JobFailed("item_created", 10, false)
		box.want(t, "The job item_created failed 10 times. The app goes on trying.")
		alarm.JobFailed("item_created", 25, true)
		box.want(t, "The job item_created failed 25 times. The app stops trying.")
	})
}

func TestBackups(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		status := filepath.Join(t.TempDir(), "last-backup")
		write := func(text string) {
			t.Helper()
			if err := errors.Join(os.WriteFile(status, []byte(text+"\n"), 0o600), os.Chtimes(status, time.Now(), time.Now())); err != nil {
				t.Fatal(err)
			}
		}
		alarm, box := started(t, status)
		go alarm.Watch(t.Context())
		time.Sleep(59 * time.Minute)
		box.want(t)
		time.Sleep(3 * time.Minute)
		box.want(t, "There is no backup yet.")
		write("ok, the first backup is being made")
		time.Sleep(time.Hour)
		box.want(t)
		write("ok")
		time.Sleep(25 * time.Hour)
		box.want(t)
		write("ok")
		last := time.Now().UTC().Format("2 January 2006, 15:04")
		time.Sleep(27 * time.Hour)
		box.want(t, "The last backup is of "+last+" UTC. There must be one every day.")
		time.Sleep(24 * time.Hour)
		box.want(t, "The last backup is of "+last+" UTC. There must be one every day.")
		write("ok, but only on this server")
		time.Sleep(time.Hour)
		box.want(t)
		// Another problem is another alert, also on the same day.
		write("it could not be made")
		time.Sleep(2 * time.Minute)
		box.want(t, "The last backup failed: it could not be made")
	})
}

func TestAlertIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		alarm, box := started(t, "")
		box.turn(true)
		alarm.JobFailed("item_created", 10, false)
		synctest.Wait()
		box.turn(false)
		time.Sleep(2 * time.Minute)
		box.want(t, "The job item_created failed 10 times. The app goes on trying.")
		time.Sleep(time.Hour)
		box.want(t)
	})
}

// The address of a chat is a password: who knows it can send there.
func TestAddressStaysOutOfTheLog(t *testing.T) {
	alarm := New(Config{Email: "", URL: "http://127.0.0.1:1/secret", BackupStatus: ""}, nil, "")
	if err := alarm.Test(t.Context()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got error %v, want one without the address", err)
	}
}

func TestSettings(t *testing.T) {
	for name, test := range map[string]struct {
		email, url, host string
		isRight          bool
	}{
		"nothing":             {"", "", "", true},
		"both":                {"ops@example.com", "https://chat.example.com/hooks/1", "mail", true},
		"email without SMTP":  {"ops@example.com", "", "", false},
		"no email address":    {"ops", "", "mail", false},
		"no web address":      {"", "chat.example.com/hooks/1", "", false},
		"another kind of URL": {"", "ftp://chat.example.com/hooks/1", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ALERT_EMAIL", test.email)
			t.Setenv("ALERT_URL", test.url)
			env := config.NewEnv()
			LoadConfig(env, mail.Config{Host: test.host})
			if err := env.Err(); (err == nil) != test.isRight {
				t.Errorf("got %v", err)
			}
		})
	}
}
