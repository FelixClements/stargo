package members

import (
	"slices"
	"testing"

	"example.com/myapp/internal/core/teams"
)

func TestWhoMayGiveARole(t *testing.T) {
	for own, want := range map[teams.Role][]string{
		"": {}, "visitor": {}, teams.RoleMember: {}, teams.RoleManager: {"member", "manager"}, teams.RoleOwner: {"member", "manager", "owner"},
	} {
		if got := canGive(own); !slices.Equal(got, want) {
			t.Errorf("%q can give %v, want %v", own, got, want)
		}
	}
}

func TestMayChangeRole(t *testing.T) {
	const member, manager, owner = teams.RoleMember, teams.RoleManager, teams.RoleOwner
	for _, test := range []struct {
		own, current, next teams.Role
		want               bool
	}{
		{owner, owner, member, true}, {owner, member, owner, true}, {owner, manager, owner, true},
		{manager, member, manager, true}, {manager, manager, member, true},
		{manager, member, owner, false}, {manager, manager, owner, false}, {manager, owner, member, false},
		{member, member, member, false}, {member, member, manager, false}, {member, manager, member, false},
		{manager, member, "made up", false}, {owner, member, "", false},
	} {
		if got := mayChangeRole(test.own, test.current, test.next); got != test.want {
			t.Errorf("%s changes %s to %s: got %v, want %v", test.own, test.current, test.next, got, test.want)
		}
	}
}
