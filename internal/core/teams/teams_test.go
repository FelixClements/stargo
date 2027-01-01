package teams_test

import (
	"slices"
	"testing"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/users"
)

func TestMain(m *testing.M) { testdb.Main(m) }

func TestAtLeast(t *testing.T) {
	ranks := []teams.Role{"visitor", teams.RoleMember, teams.RoleManager, teams.RoleOwner}
	for i, role := range ranks {
		for j, needed := range ranks {
			// Nobody has enough rights for a role that does not exist.
			if got, want := role.AtLeast(needed), i >= j && j > 0; got != want {
				t.Errorf("%s at least %s: got %v, want %v", role, needed, got, want)
			}
		}
	}
}

func TestNewUsers(t *testing.T) {
	for setting, want := range map[string][]string{
		"own-team":    {"Anna: owner of Anna", "Ben: owner of Ben", "Anna: owner of Anna"},
		"shared-team": {"Anna: owner of Everyone", "Ben: member of Everyone", "Anna: owner of Everyone"},
	} {
		t.Setenv("NEW_USERS", setting)
		welcome, database := teams.LoadConfig(config.NewEnv()), testdb.New(t)
		var got []string
		for _, name := range []string{"Anna", "Ben", "Anna"} {
			found, err := db.InCore(t.Context(), database, func(tx db.Tx) ([]teams.Membership, error) {
				id, err := users.SaveSignIn(t.Context(), tx, users.Identity{Issuer: "test", Subject: name, Email: "", EmailVerified: nil, Name: name, IsAdmin: false}, welcome)
				if err != nil {
					return nil, err
				}
				return teams.OfUser(t.Context(), tx, id)
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, team := range found {
				got = append(got, name+": "+string(team.Role)+" of "+team.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", setting, got, want)
		}
	}
}
