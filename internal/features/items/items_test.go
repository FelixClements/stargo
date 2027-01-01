package items_test

import (
	"fmt"
	"net/http"
	"testing"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/gen/api"
)

func TestMain(m *testing.M) { testdb.Main(m) }

const lamp = `{"name":%q,"note":"","quantity":3,"unitPriceCents":999,"discountPercent":15}`

func create(person apptest.Person, name string) api.Item {
	var item api.Item
	person.Want(http.StatusCreated, "POST", "items", fmt.Sprintf(lamp, name), &item)
	return item
}

func TestItem(t *testing.T) {
	app := apptest.New(t)
	item := create(app.Member, "Lamp")
	if item.TotalCents != 2547 || item.AuthorName == nil || *item.AuthorName != "member" || !item.MayChange {
		t.Errorf("got %+v, want a total of 2547 cents, by member, who may change it", item)
	}
	path := "items/" + item.Id.String()
	const change = `{"name":"Desk lamp","note":"n","quantity":1,"unitPriceCents":1000,"discountPercent":0,"version":%d}`

	var updated api.Item
	app.Member.Want(http.StatusOK, "PUT", path, fmt.Sprintf(change, 1), &updated)
	if updated.Name != "Desk lamp" || updated.TotalCents != 1000 || updated.Version != 2 {
		t.Errorf("got %+v, want Desk lamp for 1000 cents, version 2", updated)
	}
	var conflict api.Problem
	app.Member.Want(http.StatusConflict, "PUT", path, fmt.Sprintf(change, 1), &conflict)
	if conflict.Code != "version_conflict" || conflict.CurrentVersion == nil || *conflict.CurrentVersion != 2 {
		t.Errorf("got %+v, want version_conflict with current version 2", conflict)
	}
	app.Member.Want(http.StatusNoContent, "DELETE", path, "", nil)
	app.Member.Want(http.StatusNotFound, "GET", path, "", nil)
}

func TestOnlyAuthorAndManagersChangeAnItem(t *testing.T) {
	app := apptest.New(t)
	path := "items/" + create(app.Member, "Lamp").Id.String()
	const change = `{"name":"Mine now","note":"","quantity":1,"unitPriceCents":1,"discountPercent":0,"version":%d}`

	var seen api.Item
	app.Colleague.Want(http.StatusOK, "GET", path, "", &seen)
	if seen.MayChange {
		t.Error("the page would offer a colleague to change the item")
	}
	app.Colleague.Want(http.StatusForbidden, "PUT", path, fmt.Sprintf(change, 1), nil)
	app.Colleague.Want(http.StatusForbidden, "DELETE", path, "", nil)
	app.Manager.Want(http.StatusOK, "PUT", path, fmt.Sprintf(change, 1), nil)
	app.Owner.Want(http.StatusNoContent, "DELETE", path, "", nil)
}

func TestItemStaysWithoutItsAuthor(t *testing.T) {
	app := apptest.New(t)
	path := "items/" + create(app.Member, "Lamp").Id.String()
	var me api.Me
	app.Member.Want(http.StatusOK, "GET", "/api/v1/me", "", &me)
	app.Member.Want(http.StatusNoContent, "POST", "/api/v1/account/deletion", fmt.Sprintf(`{"teams":[%q,%q]}`, me.Teams[0].Id, me.Teams[1].Id), nil)
	var item api.Item
	app.Colleague.Want(http.StatusOK, "GET", path, "", &item)
	if item.Name != "Lamp" || item.AuthorName != nil {
		t.Errorf("got %+v, want the lamp without an author", item)
	}
}

func TestOtherTeamsSeeNothing(t *testing.T) {
	app := apptest.New(t)
	path := "items/" + create(app.Member, "Secret").Id.String()
	stranger := app.Stranger.InOwnTeam(app)
	create(stranger, "Theirs")

	stranger.Want(http.StatusNotFound, "GET", path, "", nil)
	stranger.Want(http.StatusNotFound, "PUT", path, fmt.Sprintf(`{"name":"x","note":"","quantity":1,"unitPriceCents":1,"discountPercent":0,"version":%d}`, 1), nil)
	stranger.Want(http.StatusNotFound, "DELETE", path, "", nil)
	var table api.ItemTable
	stranger.Want(http.StatusOK, "GET", "items", "", &table)
	if len(table.Items) != 1 || table.Items[0].Name != "Theirs" || table.Count != 1 {
		t.Errorf("got %+v, want only their own item", table)
	}
}

func TestItemTable(t *testing.T) {
	app := apptest.New(t)
	create(app.Owner, "b")
	create(app.Manager, "C")
	create(app.Owner, "a")
	for query, want := range map[string]string{
		"sort=name":                            "abC",
		"sort=name&direction=desc":             "Cba",
		"sort=author":                          "Cba",
		"":                                     "bCa",
		"sort=createdAt&direction=desc":        "aCb",
		"sort=name&pageSize=2&page=2":          "C",
		"sort=author&direction=desc&page=9999": "",
	} {
		var table api.ItemTable
		app.Member.Want(http.StatusOK, "GET", "items?"+query, "", &table)
		got := ""
		for _, item := range table.Items {
			got += item.Name
		}
		if got != want || table.Count != 3 {
			t.Errorf("%q: got %q of %d, want %q of 3", query, got, table.Count, want)
		}
	}
	var found api.ItemTable
	app.Member.Want(http.StatusOK, "GET", "items?search=c", "", &found)
	if len(found.Items) != 1 || found.Items[0].Name != "C" || found.Count != 1 {
		t.Errorf("search for c: got %+v, want only C", found)
	}
	app.Member.Want(http.StatusBadRequest, "GET", "items?sort=password", "", nil)
	app.Member.Want(http.StatusBadRequest, "GET", "items?pageSize=101", "", nil)
}

func TestInvalidItems(t *testing.T) {
	app := apptest.New(t)
	for name, body := range map[string]string{
		"empty name":     `{"name":"","note":"","quantity":1,"unitPriceCents":1,"discountPercent":0}`,
		"missing name":   `{"note":"","quantity":1,"unitPriceCents":1,"discountPercent":0}`,
		"nothing":        `{"name":"a","note":"","quantity":0,"unitPriceCents":1,"discountPercent":0}`,
		"negative price": `{"name":"a","note":"","quantity":1,"unitPriceCents":-1,"discountPercent":0}`,
		"too much off":   `{"name":"a","note":"","quantity":1,"unitPriceCents":1,"discountPercent":101}`,
		"part of a cent": `{"name":"a","note":"","quantity":1,"unitPriceCents":1.5,"discountPercent":0}`,
		"unknown field":  `{"name":"a","note":"","quantity":1,"unitPriceCents":1,"discountPercent":0,"teamId":"x"}`,
		"not valid JSON": `{"name":`,
		"unusable text":  `{"name":"a\u0000","note":"","quantity":1,"unitPriceCents":1,"discountPercent":0}`,
	} {
		if got := app.Member.Send("POST", "items", body, nil); got != http.StatusBadRequest {
			t.Errorf("%s: got status %d, want 400", name, got)
		}
	}
	app.Member.Want(http.StatusBadRequest, "GET", "items?search=%00", "", nil)
	app.Member.Want(http.StatusBadRequest, "GET", "items?search=%FF", "", nil)
}
