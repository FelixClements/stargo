package items

import (
	"testing"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/teams"
)

func TestTotal(t *testing.T) {
	for _, test := range []struct {
		quantity int32
		price    int64
		discount int32
		want     int64
	}{
		{quantity: 3, price: 999, discount: 0, want: 2997},
		{quantity: 3, price: 999, discount: 15, want: 2547}, // 25.4745
		{quantity: 1, price: 5, discount: 10, want: 5},      // 0.045 goes up
		{quantity: 3, price: 5, discount: 10, want: 14},     // 0.135, not three times 0.05
		{quantity: 2, price: 1000, discount: 100, want: 0},
	} {
		if got := totalCents(test.quantity, test.price, test.discount); got != test.want {
			t.Errorf("%d × %d cents − %d%%: got %d cents, want %d", test.quantity, test.price, test.discount, got, test.want)
		}
	}
}

func TestMayChange(t *testing.T) {
	anna, ben := uuid.New(), uuid.New()
	for name, test := range map[string]struct {
		role   teams.Role
		author *uuid.UUID
		want   bool
	}{
		"member, own item":                    {teams.RoleMember, &anna, true},
		"member, item of somebody else":       {teams.RoleMember, &ben, false},
		"member, item without an author":      {teams.RoleMember, nil, false},
		"manager, item of somebody else":      {teams.RoleManager, &ben, true},
		"owner, item without an author":       {teams.RoleOwner, nil, true},
		"unknown role, item of somebody else": {"visitor", &ben, false},
	} {
		if got := mayChange(test.role, anna, test.author); got != test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}
