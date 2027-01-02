package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/members"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

// The limits count for every address that somebody types, also one without an account.
//
// Those for an account stop many networks that work together. They also stop the owner of the
// account, so one network must never reach them alone: its own limit for that account is much
// lower. An hour can touch two periods of that limit, so it may be twice as much.
var (
	passwordsFromSite    = limits.Limit{Name: "passwords from a site for an account", Max: 10, Per: time.Hour}
	passwordsFromNetwork = limits.Limit{Name: "passwords from a network", Max: 100, Per: 15 * time.Minute}
	passwordsForAccount  = limits.Limit{Name: "passwords for an account", Max: 100, Per: time.Hour}
	emailsFromSite       = limits.Limit{Name: "emails from a site for an address", Max: 3, Per: time.Hour}
	emailsFromNetwork    = limits.Limit{Name: "emails from a network", Max: 30, Per: time.Hour}
	emailsForAddress     = limits.Limit{Name: "emails for an address", Max: 20, Per: time.Hour}
	// For a new password, and as many for another address.
	changesOfUser = limits.Limit{Name: "changes of a user", Max: 5, Per: time.Hour}
	// Nobody can guess a link. This one only stops a flood, so an office never notices it.
	linksFromNetwork = limits.Limit{Name: "links from a network", Max: 500, Per: 15 * time.Minute}
)

// What an email link is for.
const (
	forNewAccount    = "sign-up"
	forAdministrator = "administrator"
	forNewPassword   = "reset"
	forAddress       = "address"
)

// How long a link works.
var linkLifetimes = map[string]time.Duration{forNewAccount: 24 * time.Hour, forNewPassword: time.Hour, forAddress: time.Hour}

var (
	errWrongPassword = problem.New(http.StatusForbidden, "wrong_password", "The email address or the password is not right.")
	errLinkGone      = problem.New(http.StatusNotFound, "link_gone", "This link does not work any more. It is too old, or was used before. Ask for a new one.")
)

func (a *Auth) SignInApiOptions(context.Context, api.SignInApiOptionsRequestObject) (api.SignInApiOptionsResponseObject, error) {
	return api.SignInApiOptions200JSONResponse{
		Sso: a.config.SSO, Email: a.Offers("email"), SignUp: a.Offers("signUp"), Mail: a.Offers("mail"),
	}, nil
}

func (a *Auth) SignInApiWithPassword(ctx context.Context, request api.SignInApiWithPasswordRequestObject) (api.SignInApiWithPasswordResponseObject, error) {
	email, err := users.CleanEmail(request.Body.Email)
	if err != nil {
		return nil, err
	}
	cookie, err := withPassword(ctx, a, email, request.Body.Password, func(tx db.Tx, userID uuid.UUID) (*http.Cookie, error) {
		slog.InfoContext(ctx, "signed in", "user_id", userID)
		return a.newSession(ctx, tx, visitorOf(ctx), userID, a.config.EmailSession, db.Now())
	})
	if err != nil {
		return nil, err
	}
	return api.SignInApiWithPassword204Response{Headers: api.SignInApiWithPassword204ResponseHeaders{SetCookie: cookie.String()}}, nil
}

func (a *Auth) SignInApiSignUp(ctx context.Context, request api.SignInApiSignUpRequestObject) (api.SignInApiSignUpResponseObject, error) {
	return api.SignInApiSignUp204Response{}, a.requestLink(ctx, request.Body.Email, forNewAccount)
}

func (a *Auth) SignInApiForgotPassword(ctx context.Context, request api.SignInApiForgotPasswordRequestObject) (api.SignInApiForgotPasswordResponseObject, error) {
	return api.SignInApiForgotPassword204Response{}, a.requestLink(ctx, request.Body.Email, forNewPassword)
}

// requestLink does the same for every address. Only the job looks whether there is an account.
func (a *Auth) requestLink(ctx context.Context, typed, purpose string) error {
	email, err := users.CleanEmail(typed)
	if err != nil {
		return err
	}
	if err := limits.Count(ctx, a.database, emailLimits(ctx, email, purpose)...); err != nil {
		return err
	}
	_, err = db.InCore(ctx, a.database, func(tx db.Tx) (none, error) { return none{}, a.saveLink(ctx, tx, email, purpose, nil) })
	return err
}

// emailLimits has a count for each purpose, so that nobody can stop a new password by asking for accounts.
func emailLimits(ctx context.Context, email, purpose string) []limits.Attempt {
	from, about := visitorOf(ctx), purpose+"\n"+email
	return []limits.Attempt{emailsFromSite.By(from.site + "\n" + about), emailsFromNetwork.By(from.network), emailsForAddress.By(about)}
}

func (a *Auth) saveLink(ctx context.Context, tx db.Tx, email, purpose string, userID *uuid.UUID) error {
	id := db.NewID()
	err := queries.New(tx).CreateEmailLink(ctx, queries.CreateEmailLinkParams{
		ID: id, Email: email, Purpose: purpose, TokenHash: nil, ExpiresAt: db.Now().Add(linkLifetimes[purpose]), UserID: userID,
	})
	if err != nil {
		return fmt.Errorf("create link: %w", err)
	}
	return a.queue.Enqueue(ctx, tx, linkRequested{LinkID: id})
}

// linkRequested sends the link. Only the job makes the secret, so it is never stored.
type linkRequested struct {
	LinkID uuid.UUID `json:"link_id"`
}

func (linkRequested) Kind() string { return "link_requested" }

func init() { jobs.RegisterCore(sendLink) }

func sendLink(ctx context.Context, deps jobs.Deps, args linkRequested) error {
	token, hash := secret.New()
	var use users.UseOfAddress
	link, err := db.InCore(ctx, deps.Database, func(tx db.Tx) (queries.SetEmailLinkTokenRow, error) {
		q := queries.New(tx)
		link, err := q.SetEmailLinkToken(ctx, queries.SetEmailLinkTokenParams{ID: args.LinkID, TokenHash: hash, Now: db.Now()})
		if err := db.Found(err, "set secret of link"); err != nil {
			return link, err
		}
		use, err = users.FindUseOfAddress(ctx, tx, link.Email)
		return link, err
	})
	if errors.Is(err, db.ErrNotFound) {
		return nil // too old, or no longer needed
	}
	if err != nil {
		return err
	}
	isBlocked := use.IsBlocked
	if link.Purpose == forNewPassword {
		isBlocked = use.IsPasswordBlocked // and not another account, which may be of somebody else
	}
	message := mail.Message{Link: deps.PublicURL + "/link#" + token}
	switch {
	case isBlocked:
		message.Subject, message.Link = "Your account is blocked", ""
		message.Text = []mail.Line{"Somebody, probably you, wanted to use this address to sign in. But it belongs to an account that is blocked. Ask the people who run this app."}
	case link.Purpose == forNewAccount && use.HasPassword:
		message.Subject, message.Link = "You already have an account", deps.PublicURL+"/sign-in"
		message.Text = []mail.Line{
			"Somebody, probably you, wanted to make an account with this address. But you already have one.",
			"Sign in here. If you forgot your password, you can choose a new one there:",
		}
	case link.Purpose == forNewAccount:
		message.Subject = "Finish your account"
		message.Text = []mail.Line{
			"Was this not you? Then you can ignore this email.",
			"To finish your account, open this link. It works for 24 hours:",
		}
	case link.Purpose == forAddress && use.HasPassword:
		message.Subject, message.Link = "This address already belongs to an account", deps.PublicURL+"/sign-in"
		message.Text = []mail.Line{
			"Somebody, probably you, wanted to use this address for another account. But it already belongs to one, so nothing changed.",
			"To use it for the other account, first give this one another address, or delete it. You can sign in to it here:",
		}
	case link.Purpose == forAddress:
		message.Subject, message.Link = "Confirm your email address", deps.PublicURL+"/new-address#"+token
		message.Text = []mail.Line{
			"Somebody wants to use this address for their account. Was this not you? Then ignore this email. Do not open the link.",
			"To confirm it, open this link in the browser in which you are signed in. It works for 1 hour:",
		}
	case link.Purpose == forNewPassword && use.HasPassword:
		message.Subject = "Choose a new password"
		message.Text = []mail.Line{
			"Was this not you? Then you can ignore this email. Your password stays the same.",
			"To choose a new password, open this link. It works for 1 hour:",
		}
	default:
		return nil // nobody has this address here
	}
	return deps.Mail.Send(ctx, link.Email, message)
}

// findLink does not use the link up. A link to make an account stops working when the app no
// longer lets everybody in.
func (a *Auth) findLink(ctx context.Context, token string) (queries.GetEmailLinkRow, error) {
	if err := limits.Count(ctx, a.database, linksFromNetwork.By(visitorOf(ctx).network)); err != nil {
		return queries.GetEmailLinkRow{}, err
	}
	link, err := db.InCore(ctx, a.database, func(tx db.Tx) (queries.GetEmailLinkRow, error) {
		return queries.New(tx).GetEmailLink(ctx, queries.GetEmailLinkParams{TokenHash: secret.Hash(token), Now: db.Now()})
	})
	if err = db.Found(err, "find link"); errors.Is(err, db.ErrNotFound) || link.Purpose == forNewAccount && !a.config.SignUp {
		return queries.GetEmailLinkRow{}, errLinkGone
	}
	return link, err
}

func (a *Auth) SignInApiOpenLink(ctx context.Context, request api.SignInApiOpenLinkRequestObject) (api.SignInApiOpenLinkResponseObject, error) {
	link, err := a.findLink(ctx, request.Body.Token)
	if link.Purpose == forAddress {
		return nil, errLinkGone
	}
	return api.SignInApiOpenLink200JSONResponse{Email: link.Email, NewAccount: link.Purpose != forNewPassword}, err
}

func (a *Auth) SignInApiCreateAccount(ctx context.Context, request api.SignInApiCreateAccountRequestObject) (api.SignInApiCreateAccountResponseObject, error) {
	name, err := users.CleanName(request.Body.Name)
	if err != nil {
		return nil, err
	}
	cookie, err := a.useLink(ctx, request.Body.Token, request.Body.Password, func(tx db.Tx, email, purpose, hash string) (uuid.UUID, error) {
		if purpose != forNewAccount && purpose != forAdministrator {
			return uuid.Nil, errLinkGone
		}
		userID, err := createAccount(ctx, tx, email, name, hash)
		if err != nil {
			return uuid.Nil, err
		}
		if purpose == forAdministrator {
			if err := users.MakeAdministrator(ctx, tx, userID); err != nil {
				return uuid.Nil, err
			}
		}
		return userID, a.welcome.NewUser(ctx, tx, userID, name)
	})
	if err != nil {
		return nil, err
	}
	return api.SignInApiCreateAccount204Response{Headers: api.SignInApiCreateAccount204ResponseHeaders{SetCookie: cookie.String()}}, nil
}

func (a *Auth) SignInApiChoosePassword(ctx context.Context, request api.SignInApiChoosePasswordRequestObject) (api.SignInApiChoosePasswordResponseObject, error) {
	cookie, err := a.useLink(ctx, request.Body.Token, request.Body.Password, func(tx db.Tx, email, purpose, hash string) (uuid.UUID, error) {
		if purpose != forNewPassword {
			return uuid.Nil, errLinkGone
		}
		userID, err := queries.New(tx).ChangePassword(ctx, queries.ChangePasswordParams{Email: email, Hash: hash, Now: db.Now()})
		if err := db.Found(err, "change password"); errors.Is(err, db.ErrNotFound) {
			return uuid.Nil, errLinkGone
		} else if err != nil {
			return uuid.Nil, err
		}
		// Also a link to move the account to another address, which somebody else may have asked for.
		if err := queries.New(tx).DeleteEmailLinksOf(ctx, &userID); err != nil {
			return uuid.Nil, err
		}
		if _, err := DeleteUserSessions(ctx, tx, userID); err != nil {
			return uuid.Nil, err
		}
		// This is the owner, whoever tried passwords before.
		return userID, limits.Forget(ctx, tx, passwordsFromSite.By(visitorOf(ctx).site+"\n"+email), passwordsForAccount.By(email))
	})
	if err != nil {
		return nil, err
	}
	return api.SignInApiChoosePassword204Response{Headers: api.SignInApiChoosePassword204ResponseHeaders{SetCookie: cookie.String()}}, nil
}

// useLink uses up a link, does what it allows, and signs in: all together or nothing.
func (a *Auth) useLink(ctx context.Context, token, password string, do func(tx db.Tx, email, purpose, hash string) (uuid.UUID, error)) (*http.Cookie, error) {
	link, err := a.findLink(ctx, token)
	if err != nil {
		return nil, err
	}
	// This takes a while, so it is not in the transaction. Only somebody with a link gets here.
	hash, err := hashPassword(ctx, password)
	if err != nil {
		return nil, err
	}
	return db.InCore(ctx, a.database, func(tx db.Tx) (*http.Cookie, error) {
		q := queries.New(tx)
		if err := users.Lock(ctx, tx, link.Email); err != nil {
			return nil, err
		}
		if account, err := q.GetPassword(ctx, link.Email); err == nil {
			if err := users.HoldForChange(ctx, tx, account.UserID); err != nil {
				return nil, err
			}
		} else if err := db.Found(err, "find account"); !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		purpose, err := q.UseEmailLink(ctx, queries.UseEmailLinkParams{TokenHash: secret.Hash(token), Now: db.Now()})
		if err := db.Found(err, "use link"); errors.Is(err, db.ErrNotFound) {
			return nil, errLinkGone // somebody was faster
		} else if err != nil {
			return nil, err
		}
		userID, err := do(tx, link.Email, purpose, hash)
		if err != nil {
			return nil, err
		}
		// Other links for this address are of no use any more.
		if err := q.DeleteEmailLinks(ctx, link.Email); err != nil {
			return nil, fmt.Errorf("delete links: %w", err)
		}
		slog.InfoContext(ctx, "signed in with a link", "user_id", userID)
		return a.newSession(ctx, tx, visitorOf(ctx), userID, a.config.EmailSession, db.Now())
	})
}

// createAccount makes a user who signs in with a password. Somebody checked that the address is theirs.
func createAccount(ctx context.Context, tx db.Tx, email, name, hash string) (uuid.UUID, error) {
	userID, err := users.Create(ctx, tx, email, name, users.WithPassword)
	if err != nil {
		return uuid.Nil, err
	}
	if err := queries.New(tx).CreatePassword(ctx, queries.CreatePasswordParams{UserID: userID, Email: email, Hash: hash, Now: db.Now()}); err != nil {
		return uuid.Nil, fmt.Errorf("save password: %w", err)
	}
	return userID, nil
}

func (a *Auth) InvitationApiOpen(ctx context.Context, request api.InvitationApiOpenRequestObject) (api.InvitationApiOpenResponseObject, error) {
	invitation, hasAccount, err := a.findInvitation(ctx, request.Body.Token)
	if err != nil {
		return nil, err
	}
	answer := api.InvitationApiOpen200JSONResponse{
		Team: invitation.Team, InvitedBy: invitation.InvitedBy, Role: api.Role(invitation.Role), Email: invitation.Email,
		HasAccount: hasAccount, SignedInAs: nil,
	}
	if actor, ok := users.ActorFrom(ctx); ok {
		answer.SignedInAs = &actor.Email
	}
	return answer, nil
}

func (a *Auth) findInvitation(ctx context.Context, token string) (members.Invitation, bool, error) {
	if err := limits.Count(ctx, a.database, linksFromNetwork.By(visitorOf(ctx).network)); err != nil {
		return members.Invitation{}, false, err
	}
	var use users.UseOfAddress
	invitation, err := db.InCore(ctx, a.database, func(tx db.Tx) (members.Invitation, error) {
		invitation, err := members.FindInvitation(ctx, tx, token)
		if err != nil {
			return invitation, err
		}
		use, err = users.FindUseOfAddress(ctx, tx, invitation.Email)
		return invitation, err
	})
	if errors.Is(err, db.ErrNotFound) {
		err = members.ErrInvitationGone
	}
	return invitation, use.HasPassword, err
}

func (a *Auth) InvitationApiAccept(ctx context.Context, request api.InvitationApiAcceptRequestObject) (api.InvitationApiAcceptResponseObject, error) {
	if err := limits.Count(ctx, a.database, linksFromNetwork.By(visitorOf(ctx).network)); err != nil {
		return nil, err
	}
	teamID, err := db.InCore(ctx, a.database, func(tx db.Tx) (uuid.UUID, error) {
		return members.Accept(ctx, tx, request.Body.Token, users.Current(ctx).UserID)
	})
	return api.InvitationApiAccept200JSONResponse{TeamId: teamID}, err
}

func (a *Auth) InvitationApiCreateAccount(ctx context.Context, request api.InvitationApiCreateAccountRequestObject) (api.InvitationApiCreateAccountResponseObject, error) {
	name, err := users.CleanName(request.Body.Name)
	if err != nil {
		return nil, err
	}
	invitation, hasAccount, err := a.findInvitation(ctx, request.Body.Token)
	if err != nil {
		return nil, err
	}
	if hasAccount {
		return nil, users.ErrHasAccount
	}
	hash, err := hashPassword(ctx, request.Body.Password)
	if err != nil {
		return nil, err
	}
	cookie, err := db.InCore(ctx, a.database, func(tx db.Tx) (*http.Cookie, error) {
		if err := users.Lock(ctx, tx, invitation.Email); err != nil {
			return nil, err
		}
		// The secret of the invitation was only in an email, so this person can read that address.
		// They get no other team than the one of the invitation, certainly not the shared one:
		// anybody with a team can invite a stranger.
		userID, err := createAccount(ctx, tx, invitation.Email, name, hash)
		if err != nil {
			return nil, err
		}
		if _, err := members.Accept(ctx, tx, request.Body.Token, userID); err != nil {
			return nil, err
		}
		if err := queries.New(tx).DeleteEmailLinks(ctx, invitation.Email); err != nil {
			return nil, fmt.Errorf("delete links: %w", err)
		}
		return a.newSession(ctx, tx, visitorOf(ctx), userID, a.config.EmailSession, db.Now())
	})
	if err != nil {
		return nil, err
	}
	return api.InvitationApiCreateAccount204Response{Headers: api.InvitationApiCreateAccount204ResponseHeaders{SetCookie: cookie.String()}}, nil
}

// CreateAdministrator returns a link with which the first administrator makes their account. Only
// somebody who can run commands on the server can do this.
func CreateAdministrator(ctx context.Context, database *db.Database, publicURL, typed string) (string, error) {
	email, err := users.CleanEmail(typed)
	if err != nil {
		return "", err
	}
	token, hash := secret.New()
	_, err = db.InCore(ctx, database, func(tx db.Tx) (struct{}, error) {
		if use, err := users.FindUseOfAddress(ctx, tx, email); err != nil {
			return struct{}{}, err
		} else if use.HasPassword {
			return struct{}{}, errors.New("this address already has an account. To make it an administrator, run: admin grant " + email)
		}
		return struct{}{}, queries.New(tx).CreateEmailLink(ctx, queries.CreateEmailLinkParams{
			ID: db.NewID(), Email: email, Purpose: forAdministrator, TokenHash: hash, ExpiresAt: db.Now().Add(24 * time.Hour), UserID: nil,
		})
	})
	return publicURL + "/link#" + token, err
}
