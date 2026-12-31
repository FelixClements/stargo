package app

import (
	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/members"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/features/items"
)

// features answers all operations of the contract. The compiler refuses the app
// when an operation is missing here.
type features struct {
	*auth.Auth
	members.Api
	users.MeApi
	items.Items
}

// Only core gets the database. A feature gets its team from teams.Current.
func newFeatures(database *db.Database, queue *jobs.Queue, signIn *auth.Auth) features {
	return features{
		Auth:  signIn,
		Api:   members.Api{Database: database, Queue: queue},
		MeApi: users.MeApi{Database: database},
		Items: items.Items{Queue: queue},
	}
}
