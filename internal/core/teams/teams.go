// Package teams knows who is in which team, and with which role.
//
// A handler of an operation of a team starts with the person who asks:
//
//	member := teams.Current(ctx)
//	items, err := db.InTx(ctx, member.Team, ...)
package teams

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
)

// Role is what somebody may do in a team. A higher role may do everything of a lower one.
type Role string

const (
	RoleMember  Role = "member"
	RoleManager Role = "manager"
	RoleOwner   Role = "owner"
)

// AtLeast is false for an unknown role.
func (r Role) AtLeast(needed Role) bool {
	rank := map[Role]int{RoleMember: 1, RoleManager: 2, RoleOwner: 3}
	return rank[r] > 0 && rank[needed] > 0 && rank[r] >= rank[needed]
}

// Member is somebody in the team of the current request.
type Member struct {
	Team   db.Team
	UserID uuid.UUID
	Role   Role
}

// ErrNotAllowed means that this person may not do this to a record that they can see.
var ErrNotAllowed = errors.New("not allowed")

type seatKey struct{}

// WithSeat prepares a request. The access check fills the seat when it knows the team, which
// is after the address was read.
func WithSeat(ctx context.Context) context.Context {
	return context.WithValue(ctx, seatKey{}, &Member{})
}

// Sit remembers who asks. Only the access check calls it.
func Sit(ctx context.Context, member Member) {
	if seat, ok := ctx.Value(seatKey{}).(*Member); ok {
		*seat = member
	}
}

// Current returns who asks, in which team. It is only for operations with {teamId} in the address.
func Current(ctx context.Context) Member {
	seat, ok := ctx.Value(seatKey{}).(*Member)
	if !ok || seat.UserID == uuid.Nil {
		panic("teams.Current used in an operation without a team")
	}
	return *seat
}

// Find returns the role of a user in a team, or ErrNotFound for everybody else.
func Find(ctx context.Context, database *db.Database, teamID, userID uuid.UUID) (Member, error) {
	role, err := db.InCore(ctx, database, func(tx db.Tx) (string, error) {
		return queries.New(tx).GetRole(ctx, queries.GetRoleParams{TeamID: teamID, UserID: userID})
	})
	if err != nil {
		return Member{}, db.Found(err, "get role")
	}
	return Member{Team: database.Team(teamID, userID), UserID: userID, Role: Role(role)}, nil
}

// Membership is a team with the role of one user in it.
type Membership struct {
	ID   uuid.UUID
	Name string
	Role Role
}

// OfUser returns the teams of a user, sorted by name.
func OfUser(ctx context.Context, tx db.Tx, userID uuid.UUID) ([]Membership, error) {
	rows, err := queries.New(tx).ListTeamsOfUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list teams: %w", err)
	}
	teams := make([]Membership, len(rows))
	for i, row := range rows {
		teams[i] = Membership{ID: row.ID, Name: row.Name, Role: Role(row.Role)}
	}
	return teams, nil
}

// IDs returns every team, for jobs that run at fixed times.
func IDs(ctx context.Context, tx db.Tx) ([]uuid.UUID, error) {
	ids, err := queries.New(tx).ListTeamIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list teams: %w", err)
	}
	return ids, nil
}

// Create makes a team with its first owner.
func Create(ctx context.Context, tx db.Tx, name string, ownerID uuid.UUID) (uuid.UUID, error) {
	id := db.NewID()
	if err := queries.New(tx).CreateTeam(ctx, queries.CreateTeamParams{ID: id, Name: name, Now: db.Now()}); err != nil {
		return uuid.Nil, fmt.Errorf("create team: %w", err)
	}
	return id, Add(ctx, tx, id, ownerID, RoleOwner)
}

// Add puts a user in a team.
func Add(ctx context.Context, tx db.Tx, teamID, userID uuid.UUID, role Role) error {
	err := queries.New(tx).AddMember(ctx, queries.AddMemberParams{TeamID: teamID, UserID: userID, Role: string(role), Now: db.Now()})
	if err != nil {
		return fmt.Errorf("add team member: %w", err)
	}
	return nil
}

// Welcome decides in which team a new user starts.
type Welcome struct{ shared bool }

func LoadConfig(env *config.Env) Welcome {
	return Welcome{shared: env.OneOf("NEW_USERS", "own-team", "shared-team") == "shared-team"}
}

// NewUser gives a new user a team of their own, or puts them in the shared one. The first
// person in the shared team is its owner.
func (w Welcome) NewUser(ctx context.Context, tx db.Tx, userID uuid.UUID, name string) error {
	if !w.shared {
		_, err := Create(ctx, tx, name, userID)
		return err
	}
	q := queries.New(tx)
	if err := q.CreateSharedTeam(ctx, queries.CreateSharedTeamParams{ID: db.NewID(), Name: "Everyone", Now: db.Now()}); err != nil {
		return fmt.Errorf("create shared team: %w", err)
	}
	// The lock lets two people who sign in first at the same moment take turns.
	teamID, err := q.LockSharedTeam(ctx)
	if err != nil {
		return fmt.Errorf("find shared team: %w", err)
	}
	hasMembers, err := q.HasMembers(ctx, teamID)
	if err != nil {
		return fmt.Errorf("count team members: %w", err)
	}
	role := RoleOwner
	if hasMembers {
		role = RoleMember
	}
	return Add(ctx, tx, teamID, userID, role)
}
