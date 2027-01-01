package testdb

import "testing"

func TestMain(m *testing.M) { Main(m) }

// A program that was killed leaves its databases. The next one removes them, and nothing else.
func TestLeftovers(t *testing.T) {
	New(t)
	const killed, other = "apptest_0123456789abcdef_1", "apptest_shop"
	for _, name := range []string{killed, other} {
		for _, statement := range []string{"DROP DATABASE IF EXISTS ", "CREATE DATABASE "} { // this test can have been killed too
			if err := execute("", statement+name); err != nil {
				t.Fatal(err)
			}
		}
		defer func() {
			if err := execute("", "DROP DATABASE IF EXISTS "+name); err != nil {
				t.Error(err)
			}
		}()
	}
	if err := dropLeftovers(t.Context(), running); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{killed: false, other: true, program + "_1": true} {
		var exists bool
		if err := running.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists != want {
			t.Errorf("%s exists: %v, want %v", name, exists, want)
		}
	}
}
