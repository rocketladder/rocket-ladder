package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestFriendsPrivateMessagesAndPresence(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "social.json"))
	if err != nil {
		t.Fatal(err)
	}
	users, tokens := map[string]string{}, map[string]string{}
	if err = store.change(func(d *Data) error {
		for _, name := range []string{"Alice", "Basile", "Camille"} {
			u := newUser(name+"@example.org", name, "", "player")
			d.Users[u.ID] = u
			users[name] = u.ID
			tokens[name] = issue(d, u.ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	newAPI(store, false, "https://ladder.example.org").route(mux)
	call := func(user, path, body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens[user])
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", user, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	action := func(user, action, peer string, want int) {
		t.Helper()
		call(user, "/api/action", fmt.Sprintf(`{"action":%q,"user":%q,"text":"Message réservé","live":true}`, action, users[peer]), want)
	}
	if s := call("Alice", "/api/social?q=ba", "", 200); !strings.Contains(s, "Basile") || strings.Contains(s, "Basile@example.org") {
		t.Fatal(s)
	}
	if got := call("Alice", "/api/social/profile?id="+users["Basile"], "", 200); !strings.Contains(got, "Basile") || strings.Contains(got, "Basile@example.org") || strings.Contains(got, "share_game") {
		t.Fatalf("Profil public incorrect : %s", got)
	}

	action("Alice", "friend-request", "Basile", 200)
	if got := call("Basile", "/api/social/inbox", "", 200); !strings.Contains(got, `"name":"Alice"`) {
		t.Fatal(got)
	}
	action("Alice", "friend-accept", "Basile", 409)
	action("Alice", "direct-message", "Basile", 409)
	action("Basile", "friend-accept", "Alice", 200)
	peer := fmt.Sprintf(`{"peer":%q,"active":true}`, users["Basile"])
	call("Camille", "/api/social/typing", peer, 403)
	call("Alice", "/api/social/typing", peer, 200)
	call("Alice", "/api/presence", `{"game":""}`, 200)
	if got := call("Basile", "/api/social?peer="+users["Alice"], "", 200); !strings.Contains(got, `"typing":true`) {
		t.Fatal(got)
	}
	call("Alice", "/api/social/typing", fmt.Sprintf(`{"peer":%q}`, users["Basile"]), 200)
	action("Alice", "direct-message", "Basile", 200)
	if got := call("Basile", "/api/social/inbox", "", 200); !strings.Contains(got, `"unread":1`) {
		t.Fatal(got)
	}
	call("Basile", "/api/action", fmt.Sprintf(`{"action":"direct-read","user":%q,"messageID":1}`, users["Alice"]), 200)
	if got := call("Basile", "/api/social/inbox", "", 200); !strings.Contains(got, `"threads":[]`) {
		t.Fatal(got)
	}
	if s := call("Basile", "/api/social?peer="+users["Alice"], "", 200); !strings.Contains(s, "Message réservé") {
		t.Fatal(s)
	}
	call("Camille", "/api/social?peer="+users["Alice"], "", 403)
	call("Basile", "/api/presence", `{"game":"match"}`, 200)
	if s := call("Alice", "/api/social", "", 200); strings.Contains(s, `"game":"match"`) || !strings.Contains(s, `"online":true`) {
		t.Fatal(s)
	}
	action("Basile", "social-privacy", "", 200)
	if s := call("Alice", "/api/social", "", 200); !strings.Contains(s, `"game":"match"`) {
		t.Fatal(s)
	}
	if s := call("Camille", "/api/social?q=ba", "", 200); strings.Contains(s, `"game":"match"`) {
		t.Fatal(s)
	}
	action("Basile", "friend-block", "Alice", 200)
	call("Alice", "/api/social/profile?id="+users["Basile"], "", 404)

	call("Alice", "/api/social?peer="+users["Basile"], "", 403)
	action("Alice", "friend-request", "Basile", 409)
}
