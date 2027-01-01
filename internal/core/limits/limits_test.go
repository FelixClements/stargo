package limits

import (
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// Many attempts at the same moment count one by one.
func TestCountTogether(t *testing.T) {
	database := testdb.New(t)
	limit := Limit{Name: "test", Max: 5, Per: time.Hour}
	var allowed atomic.Int32
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			err := Count(t.Context(), database, limit.By("somebody"))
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
		if err := Count(t.Context(), database, other.By(who)); err != nil {
			t.Errorf("the count of %q for %s is not its own: %v", other.Name, who, err)
		}
	}
}

// People come in with every combination of limits, while old counts are removed all the time.
func TestCleanDuringCount(t *testing.T) {
	database := testdb.New(t)
	limit := Limit{Name: "short", Max: 1000, Per: time.Millisecond}
	var all sync.WaitGroup
	for i := range 20 {
		all.Go(func() {
			for n := range 30 {
				if err := Count(t.Context(), database, limit.By(fmt.Sprint(i*n%7)), limit.By(fmt.Sprint(7+i%5)), limit.By("all")); err != nil {
					t.Error(err)
				}
			}
		})
	}
	all.Go(func() {
		for range 200 {
			if _, err := db.InCore(t.Context(), database, func(tx db.Tx) (any, error) { return nil, Clean(t.Context(), tx) }); err != nil {
				t.Error(err)
			}
		}
	})
	all.Wait()
}

// Somebody who is refused by one limit must not use up the next one, which is also for others.
func TestRefusedAttemptsCountNowhere(t *testing.T) {
	database := testdb.New(t)
	mine, all := Limit{Name: "mine", Max: 2, Per: time.Hour}, Limit{Name: "all", Max: 3, Per: time.Hour}
	try := func(who, account string) bool {
		return Count(t.Context(), database, mine.By(who), all.By(account)) == nil
	}
	for i := range 10 {
		if got := try("attacker", "account"); got != (i < 2) {
			t.Errorf("attempt %d of the attacker: got %v", i+1, got)
		}
	}
	if !try("owner", "account") {
		t.Error("the attacker alone locked out the owner")
	}
	if try("owner", "account") {
		t.Error("the limit of the account does not work")
	}
	// The refused attempt of the owner did not count, so there is one left for another account.
	if !try("owner", "another account") || try("owner", "another account") {
		t.Error("a refused attempt counted for the first limit")
	}
	rows := func() int64 {
		count, err := db.InCore(t.Context(), database, func(tx db.Tx) (int64, error) {
			tag, err := tx.Exec(t.Context(), "SELECT * FROM attempts")
			return tag.RowsAffected(), err
		})
		if err != nil {
			t.Fatal(err)
		}
		return count
	}
	before := rows()
	for i := range 5 {
		try("attacker", fmt.Sprint("made up ", i))
	}
	if after := rows(); after != before {
		t.Errorf("refused attempts added %d records", after-before)
	}
}
