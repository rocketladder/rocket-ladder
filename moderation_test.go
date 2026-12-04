package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestModerationAndSupportPermissions(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "moderation.json"))
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	if err = store.change(func(d *Data) error {
		for _, role := range []string{"owner", "admin", "staff", "support", "player", "other"} {
			u := &User{ID: role, Name: role, Role: role}
			if role == "other" {
				u.Role = "player"
			}
			d.Users[role] = u
			tokens[role] = issue(d, role)
		}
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
		req.Header.Set("Authorization", "Bearer "+tokens[who])
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: %d attendu %d: %s", who, path, res.Code, want, res.Body.String())
		}
		return res.Body.String()
	}
	act := func(who, body string, want int) { call(who, "/api/action", body, want) }
	act("player", `{"action":"support-open","kind":"technical","name":"Connexion","text":"Mon problème privé."}`, 200)
	var ticket string
	store.read(func(d Data) {
		for id := range d.Tickets {
			ticket = id
		}
	})
	path := "/api/support?id=" + ticket
	call("other", path, "", 404)
	if got := call("support", path, "", 200); !strings.Contains(got, "Mon problème privé.") {
		t.Fatal(got)
	}
	act("support", fmt.Sprintf(`{"action":"support-claim","id":%q}`, ticket), 200)
	act("support", fmt.Sprintf(`{"action":"support-reply","id":%q,"text":"On regarde."}`, ticket), 200)
	act("support", `{"action":"staff-sanction","user":"player","kind":"ban","text":"Motif"}`, 409)
	act("staff", `{"action":"staff-sanction","user":"admin","kind":"ban","text":"Motif"}`, 409)
	act("staff", `{"action":"staff-sanction","user":"player","kind":"warning","text":"Motif du rappel"}`, 200)
	if got := call("player", "/api/dashboard", "", 200); !strings.Contains(got, "Motif du rappel") {
		t.Fatal(got)
	}
	act("staff", `{"action":"staff-sanction","user":"player","kind":"mute","minutes":10,"text":"Motif"}`, 200)
	act("player", `{"action":"message","text":"Bloqué"}`, 409)
	act("player", fmt.Sprintf(`{"action":"support-reply","id":%q,"text":"Le support fonctionne."}`, ticket), 200)
	act("admin", `{"action":"staff-profile","user":"player","kind":"rename","name":"Nouveau nom"}`, 200)
	act("admin", `{"action":"staff-custom-title","user":"player","title":"Pilote confirmé"}`, 200)
	act("staff", `{"action":"staff-password-reset","user":"player"}`, 409)
	act("staff", `{"action":"staff-sanction","user":"player","kind":"ban","minutes":10,"text":"Motif"}`, 200)
	call("player", "/api/dashboard", "", 401)
	act("admin", `{"action":"staff-sanction","user":"player","kind":"unban","text":"Motif"}`, 200)
	if err := store.change(func(d *Data) error { tokens["player"] = issue(d, "player"); return nil }); err != nil {
		t.Fatal(err)
	}
	call("player", "/api/dashboard", "", 200)
	act("support", fmt.Sprintf(`{"action":"support-close","id":%q}`, ticket), 200)
	act("player", fmt.Sprintf(`{"action":"support-reply","id":%q,"text":"Fermé"}`, ticket), 409)
}
