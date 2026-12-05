package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountArchiveAndRestoreThroughAPI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ladder.json")
	store, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var token, stranger string
	if err = store.change(func(d *Data) error {
		u := newUser("me@example.org", "Nova", "", "player")
		other := newUser("other@example.org", "Nova", "", "player")
		d.Users[u.ID], d.Users[other.ID] = u, other
		if err := linkAccount(d, u, Action{Platform: "epic", ID: "abc", Handle: "Nova"}); err != nil {
			return err
		}
		if err := linkAccount(d, u, Action{Platform: "steam", ID: "123", Handle: "Nova"}); err != nil {
			return err
		}
		u.Performances = []Performance{{ID: "epic-match", Account: "epic:abc", At: 1}, {ID: "steam-match", Account: "steam:123", At: 2}}
		token, stranger = issue(d, u.ID), issue(d, other.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	newAPI(store, false, "").route(mux)
	call := func(who, path, body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+who)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s HTTP %d: %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	act := func(who, body string, want int) { call(who, "/api/action", body, want) }
	act(token, `{"action":"remove-account","id":"epic:abc"}`, 200)
	archived := call(token, "/api/dashboard", "", 200)
	if !strings.Contains(archived, `"played":1`) || strings.Contains(archived, "epic-match") || !strings.Contains(archived, "steam-match") {
		t.Fatal(archived)
	}
	act(token, `{"action":"detect-account","platform":"epic","id":"abc","handle":"Nova"}`, 409)
	restore := `{"action":"restore-account","id":"epic:abc"}`
	act(stranger, restore, 409)
	// Verify that the archive survives a server restart.
	store, err = openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	newAPI(store, false, "").route(mux)
	act(token, restore, 200)
	restored := call(token, "/api/dashboard", "", 200)
	if !strings.Contains(restored, `"archived_accounts":[]`) || !strings.Contains(restored, "epic-match") || !strings.Contains(restored, "steam-match") {
		t.Fatal(restored)
	}
	act(token, restore, 409)
}

func TestAccountHistoryRetentionAndLegacyArchive(t *testing.T) {
	u := &User{Accounts: []Account{{Platform: "steam", ID: "123", Handle: "Nova"}}, Performances: []Performance{
		{ID: "old-epic", Account: "epic:abc"}, {ID: "old-steam", Account: "steam:123"},
	}}
	u.archiveLegacyAccounts()
	if archived := u.ArchivedAccounts["epic:abc"]; len(archived.Matches) != 1 || archived.Matches[0].ID != "old-epic" {
		t.Fatal(archived)
	}
	u.restoreAccountHistory("epic:abc")
	for i := 0; i <= accountMatchLimit; i++ {
		u.recordPerformance(Performance{ID: fmt.Sprint(i), Account: "steam:123"})
	}
	if len(u.Performances) != accountMatchLimit+1 || u.Performances[0].ID != "old-epic" {
		t.Fatal("Un autre compte a perdu son historique.")
	}
}
