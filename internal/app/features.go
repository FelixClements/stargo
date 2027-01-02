package app

import (
	"time"

	"example.com/myapp/internal/core/auth"
	"example.com/myapp/internal/core/browsererrors"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/core/history"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/members"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/users"
	"example.com/myapp/internal/features/items"
)

// features answers all operations of the contract. The compiler refuses the app
// when an operation is missing here.
type features struct {
	*auth.Auth
	members.Api
	users.MeApi
	history.HistoryApi
	browsererrors.BrowserErrors
	items.Items
}

// Only core gets the database. A feature gets its team from teams.Current.
func newFeatures(database *db.Database, queue *jobs.Queue, store *files.Store, zone *time.Location, signIn *auth.Auth, welcome teams.Welcome) features {
	return features{
		Auth:          signIn,
		Api:           members.Api{Welcome: welcome, Database: database, Queue: queue},
		MeApi:         users.MeApi{Welcome: welcome, Database: database, Zone: zone},
		HistoryApi:    history.HistoryApi{},
		BrowserErrors: browsererrors.BrowserErrors{Database: database},
		Items:         items.Items{Queue: queue, Files: store, Zone: zone},
	}
}
