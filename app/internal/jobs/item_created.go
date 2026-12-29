package jobs

import (
	"context"
	"fmt"

	"github.com/riverqueue/river"

	"example.com/myapp/internal/platform"
)

// ItemCreated sends an email after an item was created. Arguments are stored
// in the database: keep them small and without secrets.
type ItemCreated struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

func (ItemCreated) Kind() string { return "item_created" }

type itemCreatedWorker struct {
	river.WorkerDefaults[ItemCreated]
	mail      *platform.Mailer
	publicURL string
}

func init() {
	register(func(workers *river.Workers, deps Deps) {
		river.AddWorker(workers, &itemCreatedWorker{mail: deps.Mail, publicURL: deps.PublicURL})
	})
}

func (w *itemCreatedWorker) Work(ctx context.Context, job *river.Job[ItemCreated]) error {
	return w.mail.Send(ctx, job.Args.Email, "New item: "+job.Args.Name,
		fmt.Sprintf("You created the item %q.\n\nYour items: %s/items\n", job.Args.Name, w.publicURL))
}
