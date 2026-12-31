package limits

import (
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/testdb"
)

// Many attempts at the same moment count one by one.
func TestCountTogether(t *testing.T) {
	database := testdb.New(t)
	limit := Limit{Name: "test", Max: 5, Per: time.Hour}
	var allowed atomic.Int32
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			err := limit.Count(t.Context(), database, "somebody")
			var refused problem.Error
			switch {
			case err == nil:
				allowed.Add(1)
			case !errors.As(err, &refused) || refused.Status != http.StatusTooManyRequests || refused.Title != "Too many attempts. Try again in 60 minutes.":
				t.Errorf("got error %v", err)
			}
		})
	}
	all.Wait()
	if allowed.Load() != 5 {
		t.Errorf("%d attempts were allowed, want 5", allowed.Load())
	}
	for _, other := range []Limit{limit, {Name: "another", Max: 5, Per: time.Hour}} {
		who := "somebody"
		if other == limit {
			who = "somebody else"
		}
		if err := other.Count(t.Context(), database, who); err != nil {
			t.Errorf("the count of %q for %s is not its own: %v", other.Name, who, err)
		}
	}
}
