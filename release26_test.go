package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlansChatAndTicketDeletion(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	if err = store.change(func(d *Data) error {
		for _, role := range []string{"admin", "player", "support"} {
			u := &User{ID: role, Name: role, Role: role}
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
	for _, plan := range []string{"1m", "3m", "1y", "lifetime", "3m"} {
		call("admin", "/api/action", fmt.Sprintf(`{"action":"founder-access","user":"player","kind":"set","plan":%q}`, plan), 200)
		result := call("admin", "/api/staff/players?q=player", "", 200)
		var matches []struct {
			Plan    string `json:"pack_plan"`
			Expires int64  `json:"pack_expires_at"`
		}
		if err := json.Unmarshal([]byte(result), &matches); err != nil || len(matches) != 1 || matches[0].Plan != plan {
			t.Fatalf("forfait enregistré incorrect : %s (%v)", result, err)
		}
		if plan == "lifetime" && matches[0].Expires != 0 || plan != "lifetime" && matches[0].Expires <= now() {
			t.Fatal(result)
		}
		if got := call("player", "/api/clip-entitlement", "", 200); !strings.Contains(got, `"active":true`) {
			t.Fatal(got)
		}
	}
	call("player", "/api/action", `{"action":"message","text":"Bonjour sans compte de jeu lié"}`, 200)
	call("player", "/api/action", `{"action":"support-open","kind":"technical","name":"Ticket","text":"Exemple"}`, 200)
	var id string
	store.read(func(d Data) {
		for key := range d.Tickets {
			id = key
		}
	})
	body := func(action string) string { return fmt.Sprintf(`{"action":%q,"id":%q}`, action, id) }
	call("support", "/api/action", body("support-delete"), 409)
	call("support", "/api/action", body("support-close"), 200)
	call("player", "/api/action", body("support-delete"), 409)
	call("support", "/api/action", body("support-delete"), 200)
	call("player", "/api/support?id="+id, "", 404)
}
