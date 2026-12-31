package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/users"
)

// What a notice is about.
const (
	aboutAddress  = "address"
	aboutSignIn   = "sign-in"
	aboutDeletion = "deleted"
)

// notify tells somebody at their present address about a change that somebody else could have made.
// Call it before the change. Nothing goes to an address that may be of another person.
func (a *Auth) notify(ctx context.Context, tx db.Tx, userID uuid.UUID, about string) error {
	user, err := users.Get(ctx, tx, userID)
	if err != nil {
		return err
	}
	owns, err := users.OwnsAddress(ctx, tx, user, false)
	if err != nil || !owns {
		return err
	}
	id := db.NewID()
	if err := queries.New(tx).CreateNotice(ctx, queries.CreateNoticeParams{ID: id, Email: user.Email, About: about, UserID: userID, Now: db.Now()}); err != nil {
		return fmt.Errorf("save notice: %w", err)
	}
	return a.queue.Enqueue(ctx, tx, noticeSaved{NoticeID: id})
}

type noticeSaved struct {
	NoticeID uuid.UUID `json:"notice_id"`
}

func (noticeSaved) Kind() string { return "notice_saved" }

func init() { jobs.RegisterCore(sendNotice) }

func sendNotice(ctx context.Context, deps jobs.Deps, args noticeSaved) error {
	notice, err := db.InCore(ctx, deps.Database, func(tx db.Tx) (queries.Notice, error) { return queries.New(tx).GetNotice(ctx, args.NoticeID) })
	if err := db.Found(err, "get notice"); errors.Is(err, db.ErrNotFound) {
		return nil // sent before, or too old
	} else if err != nil {
		return err
	}
	message := mail.Message{
		Subject: "The way you sign in changed",
		Text:    []mail.Line{"Your password changed, or a connection with single sign-on was made or removed."},
		Link:    deps.PublicURL + "/forgotten-password",
	}
	switch notice.About {
	case aboutAddress:
		message = mail.Message{Subject: "Your account has another email address now", Link: "", Text: []mail.Line{
			"Your account no longer uses this email address. Links and invitations that were sent here do not work any more.",
		}}
	case aboutDeletion:
		message = mail.Message{Subject: "Your account is deleted", Link: "", Text: []mail.Line{"Your account was deleted, as you asked."}}
	}
	message.Text = append(message.Text,
		mail.Text("Was this not you? Then somebody else can use your account. Tell the people who run this app at once, so that they can block it. The number of your account is %s.", notice.UserID.String()))
	if message.Link != "" {
		message.Text = append(message.Text, "Also choose a new password here. Then look on the page of your account whether everything is right:")
	}
	if err := deps.Mail.Send(ctx, notice.Email, message); err != nil {
		return err
	}
	_, err = db.InCore(ctx, deps.Database, func(tx db.Tx) (struct{}, error) { return struct{}{}, queries.New(tx).DeleteNotice(ctx, notice.ID) })
	return err
}
