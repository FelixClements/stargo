package members

import "example.com/myapp/internal/core/teams"

// The rules about who may do what with the people in a team. Nobody can give more than they
// have, or touch somebody who has more.

// mayGive is about inviting somebody with a role, and about withdrawing that invitation.
func mayGive(own, role teams.Role) bool {
	return own.AtLeast(teams.RoleManager) && own.AtLeast(role)
}

func mayChangeRole(own, current, next teams.Role) bool {
	return mayGive(own, current) && mayGive(own, next)
}

// mayRemove is about somebody else. Everybody may leave by themselves.
func mayRemove(own, role teams.Role) bool { return mayGive(own, role) }

// canGive returns the roles that somebody may give.
func canGive(own teams.Role) []string {
	roles := []string{}
	for _, role := range []teams.Role{teams.RoleMember, teams.RoleManager, teams.RoleOwner} {
		if mayGive(own, role) {
			roles = append(roles, string(role))
		}
	}
	return roles
}
