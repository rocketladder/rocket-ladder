package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdministrationAndDirectionControlStaffAccess(t *testing.T) {
	t.Setenv("RL_STAFF_KEY", "a-test-hosting-key")
	store, err := openStore(filepath.Join(t.TempDir(), "direction.json"))
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	if err = store.change(func(d *Data) error {
		for _, role := range []string{"owner", "admin", "staff", "player"} {
			d.Users[role] = &User{ID: role, Role: role}
			tokens[role] = issue(d, role)
		}
		d.Users["player"].StaffBadge = "direction"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	api := newAPI(store, false, "")
	mux := http.NewServeMux()
	api.route(mux)
	call := func(role, body string, status int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(body))
		req.RemoteAddr = "192.0.2.1:1000"
		if role == "owner" {
			req.RemoteAddr = "192.0.2.2:1000"
		}
		req.Header.Set("Authorization", "Bearer "+tokens[role])
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s: HTTP %d: %s", role, res.Code, res.Body)
		}
	}
	grant := `{"action":"staff-access","user":"player","kind":"grant"}`
	call("admin", grant, 200)
	call("admin", `{"action":"staff-access","user":"player","kind":"admin"}`, 409)
	call("admin", `{"action":"staff-access","user":"owner","kind":"revoke"}`, 409)
	call("staff", grant, 409)
	call("player", `{"action":"admin","key":"a-test-hosting-key"}`, 409)
	keyed := `{"action":"staff-access-key","user":"player","key":"a-test-hosting-key"}`
	call("player", keyed, 409)
	call("owner", grant, 200)
	call("owner", `{"action":"staff-access","user":"player","kind":"revoke"}`, 200)
	call("owner", keyed, 200)
	store.read(func(d Data) {
		if d.Users["player"].Role != "staff" || d.Users["player"].StaffBadge != "direction" {
			t.Fatal("incorrect staff role or changed display badge")
		}
	})
}

func TestDirectionActivationRestrictedToConfiguredAccount(t *testing.T) {
	t.Setenv("RL_DIRECTION_ACCOUNT_ID", "designated")
	t.Setenv("RL_OWNER_KEY", "a-test-founder-key")
	a := newAPI(nil, false, "")
	expected := &User{ID: "designated", Role: "player"}
	other := &User{ID: "other", Role: "staff", StaffBadge: "direction"}
	d := Data{Users: map[string]*User{expected.ID: expected, other.ID: other}}
	if a.canClaimDirection(d, other) || a.claimOwner(&d, other, "a-test-founder-key") == nil {
		t.Fatal("another account could claim Direction")
	}
	if a.claimOwner(&d, expected, "wrong") == nil {
		t.Fatal("incorrect key accepted")
	}
	if !a.canClaimDirection(d, expected) || a.claimOwner(&d, expected, "a-test-founder-key") != nil {
		t.Fatal("designated account could not claim Direction")
	}
	if expected.Role != "owner" || a.canClaimDirection(d, expected) {
		t.Fatal("activation must be closed once Direction exists")
	}
}
