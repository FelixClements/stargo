package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

// Connecting an account of single sign-on to one with a password. Whoever gets this wrong gives an
// account away, so each step stands on its own:
//
//   - Only a page of this app can start it, for somebody who just showed who they are.
//   - The browser comes back with the cookie of that start, and with the session of the same person.
//   - Then the page shows which account came back. Nothing is connected before a yes. The provider
//     can still have somebody else signed in, whom the person does not know.
//   - An account that belongs to another user never moves.

// Why somebody who is signed in goes to the provider.
const (
	toProve   = "proof"
	toConnect = "connection"
)

func (a *Auth) goToSignIn(ctx context.Context, why string) (api.GoToSignIn, string, error) {
	cookie, address, err := a.start(ctx, attempt{Next: "/account", For: why, User: users.Current(ctx).UserID})
	if err != nil {
		slog.WarnContext(ctx, "sign-in service cannot be reached", "cause", err)
		return api.GoToSignIn{}, "", errUnreachable
	}
	return api.GoToSignIn{Url: address}, cookie.String(), nil
}

func (a *Auth) AccountApiProveWithSso(ctx context.Context, _ api.AccountApiProveWithSsoRequestObject) (api.AccountApiProveWithSsoResponseObject, error) {
	answer, cookie, err := a.goToSignIn(ctx, toProve)
	return api.AccountApiProveWithSso200JSONResponse{Body: answer, Headers: api.AccountApiProveWithSso200ResponseHeaders{SetCookie: cookie}}, err
}

func (a *Auth) AccountApiConnect(ctx context.Context, _ api.AccountApiConnectRequestObject) (api.AccountApiConnectResponseObject, error) {
	if err := a.change(ctx, func(db.Tx, users.Person) error { return nil }); err != nil {
		return nil, err
	}
	answer, cookie, err := a.goToSignIn(ctx, toConnect)
	return api.AccountApiConnect200JSONResponse{Body: answer, Headers: api.AccountApiConnect200ResponseHeaders{SetCookie: cookie}}, err
}

// returned handles somebody who was signed in, and comes back from the provider.
func (a *Auth) returned(r *http.Request, started attempt, identity users.Identity, provenAt time.Time) error {
	ctx, session := r.Context(), a.visitor(r).session
	if db.Now().After(provenAt.Add(provenLifetime)) {
		return problem.New(http.StatusForbidden, "not_asked", "The sign-in service did not ask who you are. Sign out there first, and try again.")
	}
	_, err := db.InCore(ctx, a.database, func(tx db.Tx) (none, error) {
		if err := users.Hold(ctx, tx, started.User); err != nil {
			return none{}, err
		}
		current, err := findSession(ctx, tx, session)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return none{}, err
		}
		if err != nil || current.UserID != started.User {
			return none{}, problem.New(http.StatusForbidden, "other_session", "You are no longer signed in as the person who started this. Sign in, and try again.")
		}
		owner, err := users.OwnerOfIdentity(ctx, tx, identity.Issuer, identity.Subject)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return none{}, err
		}
		isMine, isTaken := err == nil && owner == started.User, err == nil && owner != started.User
		switch {
		case started.For == toProve && isMine:
			return none{}, prove(ctx, tx, started.User, session, provenAt)
		case started.For == toProve:
			return none{}, problem.New(http.StatusForbidden, "other_identity", "At the sign-in service you are somebody else than here. Sign out there first, and try again.")
		case started.For != toConnect:
			return none{}, errors.New("a sign-in for an unknown reason")
		case isTaken:
			return none{}, users.ErrIdentityTaken
		case isMine:
			return none{}, nil
		case !isProven(current):
			return none{}, errProveFirst
		}
		saved := users.ForDatabase(identity)
		err = queries.New(tx).SaveWaitingIdentity(ctx, queries.SaveWaitingIdentityParams{
			SessionHash: current.TokenHash, Issuer: saved.Issuer, Subject: saved.Subject, Email: saved.Email, EmailVerified: saved.EmailVerified,
			IsAdmin: saved.IsAdmin, ShownAs: users.Describe(identity), ExpiresAt: db.Now().Add(provenLifetime),
		})
		if err != nil {
			return none{}, fmt.Errorf("save waiting identity: %w", err)
		}
		return none{}, nil
	})
	return err
}

func (a *Auth) AccountApiConfirmConnection(ctx context.Context, _ api.AccountApiConfirmConnectionRequestObject) (api.AccountApiConfirmConnectionResponseObject, error) {
	return api.AccountApiConfirmConnection204Response{}, a.change(ctx, func(tx db.Tx, user users.Person) error {
		waiting, err := queries.New(tx).TakeWaitingIdentity(ctx, queries.TakeWaitingIdentityParams{SessionHash: secret.Hash(visitorOf(ctx).session), Now: db.Now()})
		if err := db.Found(err, "take waiting identity"); errors.Is(err, db.ErrNotFound) {
			return problem.New(http.StatusConflict, "nothing_waits", "This took too long. Start connecting again.")
		} else if err != nil {
			return err
		}
		if err := a.notify(ctx, tx, user.UserID, aboutSignIn); err != nil {
			return err
		}
		return users.Connect(ctx, tx, queries.CreateIdentityParams{
			Issuer: waiting.Issuer, Subject: waiting.Subject, UserID: user.UserID,
			Email: waiting.Email, EmailVerified: waiting.EmailVerified, IsAdmin: waiting.IsAdmin,
		})
	})
}

func (a *Auth) AccountApiDisconnect(ctx context.Context, _ api.AccountApiDisconnectRequestObject) (api.AccountApiDisconnectResponseObject, error) {
	return api.AccountApiDisconnect204Response{}, a.change(ctx, func(tx db.Tx, user users.Person) error {
		if _, err := passwordOf(ctx, tx, user.UserID); errors.Is(err, db.ErrNotFound) {
			return errOnlyWayIn
		} else if err != nil {
			return err
		}
		// Rights that came from there go too. Those of the app itself stay, with the password.
		if rights, err := users.RightsOf(ctx, tx, user.UserID); err != nil {
			return err
		} else if !rights.OfApp {
			if err := users.KeepAdministrator(ctx, tx, user.UserID, a.ways()); err != nil {
				return err
			}
		}
		if err := a.endOtherAccess(ctx, tx, user.UserID); err != nil {
			return err
		}
		return users.Disconnect(ctx, tx, user.UserID)
	})
}
