package api

import (
	"fmt"
	"net/http"
	"testing"

	"example.com/myapp/internal/api/gen"
)

func createItem(b browser, name string) gen.Item {
	b.t.Helper()
	var item gen.Item
	b.want(http.StatusCreated, "POST", "/api/v1/items", fmt.Sprintf(`{"name":%q,"note":""}`, name), &item)
	return item
}

func init() {
	ownership["Items_create"] = func(t *testing.T, owner, stranger browser) {
		createItem(owner, "mine")
		createItem(stranger, "theirs")
		var list gen.ItemList
		stranger.want(http.StatusOK, "GET", "/api/v1/items", "", &list)
		if len(list.Items) != 1 || list.Items[0].Name != "theirs" {
			t.Errorf("got %+v, want only the stranger's own item", list.Items)
		}
	}
	ownership["Items_list"] = func(t *testing.T, owner, stranger browser) {
		createItem(owner, "mine")
		createItem(stranger, "theirs")
		var list gen.ItemList
		stranger.want(http.StatusOK, "GET", "/api/v1/items", "", &list)
		if len(list.Items) != 1 || list.Items[0].Name != "theirs" {
			t.Errorf("got %+v, want only the stranger's own item", list.Items)
		}
	}
	ownership["Items_get"] = func(t *testing.T, owner, stranger browser) {
		path := "/api/v1/items/" + createItem(owner, "mine").Id.String()
		stranger.want(http.StatusNotFound, "GET", path, "", nil)
	}
	ownership["Items_update"] = func(t *testing.T, owner, stranger browser) {
		path := "/api/v1/items/" + createItem(owner, "mine").Id.String()
		stranger.want(http.StatusNotFound, "PUT", path, `{"name":"stolen","note":"","version":1}`, nil)
		// A wrong version must not reveal that the item exists.
		stranger.want(http.StatusNotFound, "PUT", path, `{"name":"stolen","note":"","version":9}`, nil)
		var item gen.Item
		owner.want(http.StatusOK, "GET", path, "", &item)
		if item.Name != "mine" {
			t.Errorf("the stranger changed the item to %q", item.Name)
		}
	}
	ownership["Items_delete"] = func(t *testing.T, owner, stranger browser) {
		path := "/api/v1/items/" + createItem(owner, "mine").Id.String()
		stranger.want(http.StatusNotFound, "DELETE", path, "", nil)
		owner.want(http.StatusOK, "GET", path, "", nil)
	}
}

func TestItemRules(t *testing.T) {
	owner, _, _ := newApp(t)
	for name, body := range map[string]string{
		"empty name":     `{"name":"","note":""}`,
		"missing name":   `{"note":""}`,
		"unknown field":  `{"name":"a","note":"","ownerId":"someone"}`,
		"wrong type":     `{"name":1,"note":""}`,
		"not valid JSON": `{"name":`,
	} {
		t.Run(name, func(t *testing.T) {
			browser{t, owner.handler, owner.user, nil}.want(http.StatusBadRequest, "POST", "/api/v1/items", body, nil)
		})
	}

	path := "/api/v1/items/" + createItem(owner, "first").Id.String()
	var updated gen.Item
	owner.want(http.StatusOK, "PUT", path, `{"name":"second","note":"n","version":1}`, &updated)
	if updated.Name != "second" || updated.Version != 2 {
		t.Errorf("got %+v, want name second and version 2", updated)
	}
	var conflict gen.Problem
	owner.want(http.StatusConflict, "PUT", path, `{"name":"third","note":"","version":1}`, &conflict)
	if conflict.Code != "version_conflict" || conflict.CurrentVersion == nil || *conflict.CurrentVersion != 2 {
		t.Errorf("got %+v, want version_conflict with current version 2", conflict)
	}
	owner.want(http.StatusNoContent, "DELETE", path, "", nil)
	owner.want(http.StatusNotFound, "GET", path, "", nil)
}

func TestItemPaging(t *testing.T) {
	owner, _, _ := newApp(t)
	for i := range 5 {
		createItem(owner, fmt.Sprint(i))
	}
	names, path := "", "/api/v1/items?limit=2"
	for range 5 {
		var page gen.ItemList
		owner.want(http.StatusOK, "GET", path, "", &page)
		for _, item := range page.Items {
			names += item.Name
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/v1/items?limit=2&cursor=" + *page.NextCursor
	}
	if names != "43210" {
		t.Errorf("got items %q, want each item once, newest first", names)
	}
	owner.want(http.StatusBadRequest, "GET", "/api/v1/items?cursor=made-up", "", nil)
	owner.want(http.StatusBadRequest, "GET", "/api/v1/items?limit=101", "", nil)
}

func TestAdminItemTable(t *testing.T) {
	owner, stranger, admin := newApp(t)
	createItem(owner, "b")
	createItem(stranger, "C")
	createItem(owner, "a")
	for query, want := range map[string]string{
		"sort=name":                           "abC",
		"sort=name&direction=desc":            "Cba",
		"sort=owner":                          "baC",
		"":                                    "bCa",
		"sort=createdAt&direction=desc":       "aCb",
		"sort=name&pageSize=2&page=2":         "C",
		"sort=owner&direction=desc&page=9999": "",
	} {
		var table gen.AdminItemTable
		admin.want(http.StatusOK, "GET", "/api/v1/admin/items?"+query, "", &table)
		got := ""
		for _, item := range table.Items {
			got += item.Name
		}
		if got != want || table.Total != 3 {
			t.Errorf("%q: got %q of %d, want %q of 3", query, got, table.Total, want)
		}
	}
	admin.want(http.StatusBadRequest, "GET", "/api/v1/admin/items?sort=password", "", nil)
}
