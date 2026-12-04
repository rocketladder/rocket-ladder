package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaffPasswordRecovery(t *testing.T) {
	player := &User{ID: "player", Password: "old", Role: "player"}
	staff := &User{ID: "staff", Role: "staff"}
	admin := &User{ID: "admin", Password: "protected", Role: "admin"}
	d := &Data{Users: map[string]*User{player.ID: player, staff.ID: staff, admin.ID: admin},
		Sessions: map[string]Session{"old-session": {User: player.ID}, "other-session": {User: admin.ID}}}
	if _, err := startStaffReset(d, player, admin, 1000); err == nil {
		t.Fatal("ordinary player issued a reset")
	}
	if _, err := startStaffReset(d, staff, admin, 1000); err == nil {
		t.Fatal("staff issued a reset for an administrator")
	}
	code, err := startStaffReset(d, staff, player, 1000)
	if err != nil || len(code) != 24 || d.PasswordResets[player.ID].Digest == code {
		t.Fatal("missing or plaintext code", err)
	}
	if err := completeStaffReset(d, player.ID, hashToken(code), "new", 1900); err == nil {
		t.Fatal("expired code accepted")
	}
	if err := completeStaffReset(d, admin.ID, hashToken(code), "new", 1010); err == nil {
		t.Fatal("code accepted for a different account")
	}
	old := code
	code, err = startStaffReset(d, staff, player, 1010)
	if err != nil || staffCodeValid(*d, player.ID, hashToken(old), 1011) {
		t.Fatal("replaced code still valid", err)
	}
	if err := completeStaffReset(d, player.ID, hashToken(code), "new", 1011); err != nil {
		t.Fatal(err)
	}
	if player.Password != "new" || len(d.Sessions) != 1 || d.Sessions["other-session"].User != admin.ID {
		t.Fatal("incorrect password or session state")
	}
	if staffCodeValid(*d, player.ID, hashToken(code), 1012) {
		t.Fatal("reused code accepted")
	}
}

func TestPublicEmailRecoveryDisabled(t *testing.T) {
	api := newAPI(nil, false, "")
	mux := http.NewServeMux()
	api.route(mux)
	for _, path := range []string{"/api/password/request", "/api/password/confirm"} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
		if res.Code != http.StatusGone {
			t.Fatalf("%s: got HTTP %d", path, res.Code)
		}
	}
}

func TestStaffRecoveryThroughAPI(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	var staffToken, playerToken, playerID string
	if err := store.change(func(d *Data) error {
		staff := newUser("staff@example.org", "Staff", "", "staff")
		player := newUser("player@example.org", "Même pseudo", password("ancien-secret"), "player")
		collision := newUser("other@example.org", "Même pseudo", "", "player")
		d.Users[staff.ID], d.Users[player.ID], d.Users[collision.ID] = staff, player, collision
		staffToken, playerToken = issue(d, staff.ID), issue(d, player.ID)
		playerID = player.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	newAPI(store, false, "").route(mux)
	call := func(method, path, token string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		if path == "/api/login" {
			req.RemoteAddr = "192.0.2.2:12345"
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s: HTTP %d: %s", path, res.Code, res.Body)
		}
		return res
	}
	res := call("GET", "/api/staff/players?q="+playerID, staffToken, nil, 200)
	var players []PublicUser
	if err := json.Unmarshal(res.Body.Bytes(), &players); err != nil || len(players) != 1 || players[0].ID != playerID {
		t.Fatalf("search result: %s (%v)", res.Body, err)
	}
	call("GET", "/api/staff/players?q="+playerID, playerToken, nil, 403)
	issueCode := map[string]string{"action": "staff-password-reset", "user": playerID}
	call("POST", "/api/action", playerToken, issueCode, 409)
	res = call("POST", "/api/action", staffToken, issueCode, 200)
	var issued map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &issued); err != nil || issued["code"] == "" {
		t.Fatal("missing recovery code", err)
	}
	call("POST", "/api/password/staff-confirm", "", map[string]string{
		"id": playerID, "code": issued["code"], "password": "nouveau-secret",
	}, 200)
	call("GET", "/api/dashboard", playerToken, nil, 401)
	call("POST", "/api/login", "", map[string]string{"email": "player@example.org", "password": "nouveau-secret"}, 200)
}
