package items

import (
	"github.com/google/uuid"

	"example.com/myapp/internal/core/money"
	"example.com/myapp/internal/core/teams"
)

// The rules of this feature, without a database. rules_test.go has an exact example of each.

// totalCents is quantity times price, minus the discount. Only the total is rounded.
func totalCents(quantity int32, unitPriceCents int64, discountPercent int32) int64 {
	return money.Percent(int64(quantity)*unitPriceCents, 100-int64(discountPercent))
}

// mayChange says who may change or delete an item: its author, and every manager of the team.
func mayChange(role teams.Role, userID uuid.UUID, author *uuid.UUID) bool {
	return role.AtLeast(teams.RoleManager) || author != nil && *author == userID
}
