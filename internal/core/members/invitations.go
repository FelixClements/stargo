package members

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/secret"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/gen/api"
)

const invitationLifetime = 7 * 24 * time.Hour

// Without these, somebody could let the app send endless email to strangers. The last one is for
// all teams together. Nobody reaches it alone, because then others could not invite that person.
var (
	fromUserToAddress = limits.Limit{Name: "invitations of a user for an address", Max: 5, Per: 24 * time.Hour}
	fromTeamToAddress = limits.Limit{Name: "invitations of a team for an address", Max: 10, Per: 24 * time.Hour}
	invitationsOfUser = limits.Limit{Name: "invitations of a user", Max: 100, Per: 24 * time.Hour}
	invitationsOfTeam = limits.Limit{Name: "invitations of a team", Max: 100, Per: 24 * time.Hour}
	toAddress         = limits.Limit{Name: "invitations for an address", Max: 50, Per: 24 * time.Hour}
)

func (h Api) InvitationsApiList(ctx context.Context, _ api.InvitationsApiListRequestObject) (api.InvitationsApiListResponseObject, error) {
	member := teams.Current(ctx)
	rows, err := db.InCore(ctx, h.Database, func(tx db.Tx) ([]queries.ListInvitationsRow, error) {
		return queries.New(tx).ListInvitations(ctx, queries.ListInvitationsParams{TeamID: member.Team.ID(), Now: db.Now()})
	})
	if err != nil {
		return nil, fmt.Errorf("list invitations: %w", err)
	}
	response := api.InvitationsApiList200JSONResponse{Invitations: make([]api.Invitation, len(rows))}
	for i, row := range rows {
		response.Invitations[i] = api.Invitation{
			Id: row.ID, Email: row.Email, Role: api.Role(row.Role), InvitedBy: row.InvitedBy, ExpiresAt: row.ExpiresAt,
			MayChange: mayGive(member.Role, teams.Role(row.Role)),
		}
	}
	return response, nil
}

func (h Api) InvitationsApiCreate(ctx context.Context, request api.InvitationsApiCreateRequestObject) (api.InvitationsApiCreateResponseObject, error) {
	member, role := teams.Current(ctx), teams.Role(request.Body.Role)
	email, err := users.CleanEmail(request.Body.Email)
	if err != nil {
		return nil, err
	}
	if !mayGive(member.Role, role) {
		return nil, teams.ErrNotAllowed
	}
	return api.InvitationsApiCreate204Response{}, change(ctx, h.Database, func(tx db.Tx, team uuid.UUID, own teams.Role) error {
		q, now := queries.New(tx), db.Now()
		people, err := users.WithAddress(ctx, tx, email)
		if err != nil {
			return err
		}
		for _, person := range people {
			if _, err := teams.RoleOf(ctx, tx, team, person); err == nil {
				return problem.New(http.StatusConflict, "already_member", "Somebody with this address is already in the team.")
			} else if !errors.Is(err, db.ErrNotFound) {
				return err
			}
		}
		earlier, err := q.GetInvitationRoleByEmail(ctx, queries.GetInvitationRoleByEmailParams{TeamID: team, Email: email, Now: now})
		if err := db.Found(err, "find invitation"); err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if !mayGive(own, role) || earlier != "" && !mayGive(own, teams.Role(earlier)) {
			return teams.ErrNotAllowed
		}
		// Only now, so that an invitation that is refused does not count.
		ofUser, ofTeam := member.UserID.String(), team.String()
		err = limits.CountIn(ctx, tx, fromUserToAddress.By(ofUser+"\n"+email), fromTeamToAddress.By(ofTeam+"\n"+email),
			invitationsOfUser.By(ofUser), invitationsOfTeam.By(ofTeam), toAddress.By(email))
		if err != nil {
			return err
		}
		id := db.NewID()
		err = q.SaveInvitation(ctx, queries.SaveInvitationParams{
			ID: id, TeamID: team, Email: email, Role: string(role), InvitedBy: member.UserID, Now: now, ExpiresAt: now.Add(invitationLifetime),
		})
		if err != nil {
			return fmt.Errorf("save invitation: %w", err)
		}
		return h.Queue.Enqueue(ctx, tx, invitationSaved{InvitationID: id})
	})
}

func (h Api) InvitationsApiDelete(ctx context.Context, request api.InvitationsApiDeleteRequestObject) (api.InvitationsApiDeleteResponseObject, error) {
	return api.InvitationsApiDelete204Response{}, change(ctx, h.Database, func(tx db.Tx, team uuid.UUID, own teams.Role) error {
		q := queries.New(tx)
		role, err := q.GetInvitationRole(ctx, queries.GetInvitationRoleParams{TeamID: team, ID: request.Id})
		if err := db.Found(err, "find invitation"); err != nil {
			return err
		}
		if !mayGive(own, teams.Role(role)) {
			return teams.ErrNotAllowed
		}
		return q.DeleteInvitation(ctx, queries.DeleteInvitationParams{TeamID: team, ID: request.Id})
	})
}

// invitationSaved sends the link. Only the job makes the secret, so it is never stored.
type invitationSaved struct {
	InvitationID uuid.UUID `json:"invitation_id"`
}

func (invitationSaved) Kind() string { return "invitation_saved" }

func init() { jobs.RegisterCore(sendInvitation) }

func sendInvitation(ctx context.Context, deps jobs.Deps, args invitationSaved) error {
	token, hash := secret.New()
	invitation, err := db.InCore(ctx, deps.Database, func(tx db.Tx) (Invitation, error) {
		_, err := queries.New(tx).SetInvitationToken(ctx, queries.SetInvitationTokenParams{ID: args.InvitationID, TokenHash: hash, Now: db.Now()})
		if err := db.Found(err, "set secret of invitation"); err != nil {
			return Invitation{}, err
		}
		return FindInvitation(ctx, tx, token)
	})
	if errors.Is(err, db.ErrNotFound) {
		return nil // withdrawn, replaced or too old
	}
	if err != nil {
		return err
	}
	return deps.Mail.Send(ctx, invitation.Email, mail.Message{
		Subject: mail.Text("Invitation for the team %s", invitation.Team),
		Text: []mail.Line{
			mail.Text("%s invites you to the team %s.", invitation.InvitedBy, invitation.Team),
			"Do you not know this person? Then you can ignore this email.",
			"To join, open this link. It works for 7 days:",
		},
		Link: deps.PublicURL + "/invitation#" + token,
	})
}

// Invitation is what somebody with the link may know.
type Invitation struct {
	Email, Team, InvitedBy string
	Role                   teams.Role
	teamID                 uuid.UUID
}

// ErrInvitationGone is the answer to somebody with a link that does not work.
var ErrInvitationGone = problem.New(http.StatusNotFound, "invitation_gone",
	"This invitation does not work any more. It is too old, was used before, or was withdrawn. Ask for a new one.")

// FindInvitation does not use it up.
func FindInvitation(ctx context.Context, tx db.Tx, token string) (Invitation, error) {
	row, err := queries.New(tx).GetInvitation(ctx, queries.GetInvitationParams{TokenHash: secret.Hash(token), Now: db.Now()})
	return Invitation{Email: row.Email, Team: row.Team, InvitedBy: row.InvitedBy, Role: teams.Role(row.Role), teamID: row.TeamID}, db.Found(err, "find invitation")
}

// Accept uses the invitation up and puts the user in the team. Only somebody whose address was
// checked and is the invited one can do this.
func Accept(ctx context.Context, tx db.Tx, token string, userID uuid.UUID) (uuid.UUID, error) {
	if err := users.Hold(ctx, tx, userID); err != nil {
		return uuid.Nil, err
	}
	invitation, err := FindInvitation(ctx, tx, token)
	if errors.Is(err, db.ErrNotFound) {
		return uuid.Nil, ErrInvitationGone
	}
	if err != nil {
		return uuid.Nil, err
	}
	people, err := users.WithAddress(ctx, tx, invitation.Email)
	if err != nil {
		return uuid.Nil, err
	}
	if !slices.Contains(people, userID) {
		return uuid.Nil, problem.New(http.StatusForbidden, "other_address",
			"This invitation is for "+invitation.Email+". Sign out, and sign in with that address.")
	}
	if err := teams.Lock(ctx, tx, invitation.teamID); errors.Is(err, db.ErrNotFound) {
		return uuid.Nil, ErrInvitationGone
	} else if err != nil {
		return uuid.Nil, err
	}
	// In the meantime, somebody may have used, withdrawn or changed it.
	role, err := queries.New(tx).UseInvitation(ctx, queries.UseInvitationParams{TokenHash: secret.Hash(token), Now: db.Now()})
	if err := db.Found(err, "use invitation"); errors.Is(err, db.ErrNotFound) {
		return uuid.Nil, ErrInvitationGone
	} else if err != nil {
		return uuid.Nil, err
	}
	current, err := teams.RoleOf(ctx, tx, invitation.teamID, userID)
	switch {
	case errors.Is(err, db.ErrNotFound):
		return invitation.teamID, teams.Add(ctx, tx, invitation.teamID, userID, teams.Role(role))
	case err != nil:
		return uuid.Nil, err
	case !current.AtLeast(teams.Role(role)):
		return invitation.teamID, teams.SetRole(ctx, tx, invitation.teamID, userID, teams.Role(role))
	}
	return invitation.teamID, nil
}

// WithdrawAll ends the invitations that somebody sent, in every team.
func WithdrawAll(ctx context.Context, tx db.Tx, userID uuid.UUID) error {
	return queries.New(tx).DeleteInvitationsFrom(ctx, userID)
}

// ForgetAddress ends the invitations for an address that somebody gave up.
func ForgetAddress(ctx context.Context, tx db.Tx, email string) error {
	return queries.New(tx).DeleteInvitationsFor(ctx, email)
}

// Clean removes invitations that are too old.
func Clean(ctx context.Context, tx db.Tx) error {
	return queries.New(tx).DeleteExpiredInvitations(ctx, db.Now())
}
