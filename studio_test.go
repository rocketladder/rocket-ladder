package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestLeagueAndAccounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ladder.json")
	store, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	api := newAPI(store, true, "")
	mux := http.NewServeMux()
	api.route(mux)
	call := func(method, path, token string, in any, status int) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(in)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.RemoteAddr = secret(8) + ":1234"
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s wanted %d got %d: %s", path, status, w.Code, w.Body.String())
		}
		return w
	}
	tokens := map[string]string{}
	for _, name := range []string{"Nova", "Drift", "Astra", "Turbo"} {
		res := call("POST", "/api/login", "", map[string]any{"email": strings.ToLower(name) + "@example.test", "password": "testing-secret-123", "name": name, "register": true}, 200)
		var session struct{ Token string }
		_ = json.Unmarshal(res.Body.Bytes(), &session)
		tokens[name] = session.Token
		call("POST", "/api/action", session.Token, Action{Action: "queue", Mode: "2v2"}, 200)
	}
	call("GET", "/api/dashboard", "", nil, 401)
	call("POST", "/api/oauth/start", "", map[string]string{"provider": "google"}, 503)
	call("POST", "/api/login", "", map[string]any{"email": "nova@example.test", "password": "wrong-wrong"}, 401)
	var m Match
	byID := map[string]string{}
	store.read(func(d Data) {
		for _, match := range d.Matches {
			m = *match
		}
		for id, u := range d.Users {
			byID[id] = tokens[u.Name]
		}
	})
	if len(m.Blue) != 2 || len(m.Orange) != 2 {
		t.Fatal("Équipes incomplètes")
	}
	call("POST", "/api/action", byID[m.Blue[0]], Action{Action: "report", ID: m.ID, Blue: 4, Orange: 1}, 200)
	call("POST", "/api/action", byID[m.Orange[0]], Action{Action: "report", ID: m.ID, Blue: 4, Orange: 1}, 200)
	call("POST", "/api/action", byID[m.Orange[0]], Action{Action: "report", ID: m.ID, Blue: 4, Orange: 1}, 409)
	call("POST", "/api/action", tokens["Nova"], Action{Action: "profile", Name: "Nova Prime", Platform: "steam", ID: "123", Handle: "Nova", Live: true}, 200)
	call("POST", "/api/action", tokens["Nova"], Action{Action: "live", LiveData: LiveData{Score: 420, Mode: "2v2"}}, 200)
	call("POST", "/api/action", tokens["Nova"], Action{Action: "message", Text: "Cherche une équipe", Mode: "2v2", Kind: "lfg"}, 200)
	call("POST", "/api/action", tokens["Drift"], Action{Action: "delete-message", ID: "bad"}, 409)
	clip := Performance{ID: "guid", At: now(), Goals: 3, Shots: 5, Mode: "2v2"}
	call("POST", "/api/action", tokens["Nova"], Action{Action: "telemetry", Performance: clip}, 200)
	call("POST", "/api/action", tokens["Nova"], Action{Action: "telemetry", Performance: clip}, 200)
	result := call("GET", "/api/dashboard", tokens["Nova"], nil, 200)
	for _, want := range []string{"Nova Prime", "live_players", "leaderboards", "league_history", "Cherche une équipe"} {
		if !strings.Contains(result.Body.String(), want) {
			t.Fatalf("Champ absent : %s", want)
		}
	}
	if strings.Contains(result.Body.String(), "nova@example.test") || strings.Contains(result.Body.String(), tokens["Nova"]) {
		t.Fatal("Donnée privée exposée")
	}
	loaded, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded.read(func(d Data) {
		if d.Matches[m.ID].Status != "done" {
			t.Error("Match perdu")
		}
		for _, u := range d.Users {
			if u.Name == "Nova Prime" && (len(u.Performances) != 1 || len(u.Progress) != 1) {
				t.Error("Historique incorrect")
			}
		}
	})
}

func TestStringEncodedGamePacket(t *testing.T) {
	var packet Packet
	frame := `{"Event":"UpdateState","Data":"{\"MatchGuid\":\"TestMatch\",\"Players\":[{\"Name\":\"NovaΩ\",\"PrimaryId\":\"Epic|123abc|0\",\"TeamNum\":0,\"Goals\":2}]}"}`
	if err := json.Unmarshal([]byte(frame), &packet); err != nil {
		t.Fatal(err)
	}
	candidate := soloGameAccount(packet.Data.Players)
	if candidate != (Account{Platform: "epic", ID: "123abc", Handle: "NovaΩ"}) ||
		packet.Data.MatchGuid != "TestMatch" || packet.Data.Players[0].Goals != 2 {
		t.Fatalf("Paquet incorrect : %+v", packet)
	}
}

func TestGameSocket(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		ws, err := u.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"Event":"PlayerJoined","Data":{"MatchGuid":"GameA","PrimaryId":"Steam|123|0","PlayerName":"Nova"}}`))
		frame := `{"Event":"UpdateState","Data":{"MatchGuid":"GameA","Players":[{"Name":"Nova","PrimaryId":"Steam|123|0","TeamNum":0,"Goals":2,"Score":480}],"Game":{"Teams":[{"TeamNum":0,"Score":3},{"TeamNum":1,"Score":1}],"PlaylistId":11}}}`
		_ = ws.WriteMessage(websocket.TextMessage, []byte(frame))
		_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"Event":"MatchEnded","Data":{"MatchGuid":"GameA","WinnerTeamNum":0}}`))
	}))
	defer server.Close()
	socket, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var stored Performance
	var candidate Account
	var eventCandidate Account
	watchSocket(ctx, socket, func() Account { return Account{Platform: "steam", ID: "123"} }, nil, func(state GameState) {
		if state.Status == "Événement joueur reçu" {
			eventCandidate = state.Candidate
		}
		if state.Candidate.ID != "" {
			candidate = state.Candidate
		}
	}, func(a Action) {
		if a.Action == "telemetry" {
			stored = a.Performance
		}
	})
	if eventCandidate != candidate {
		t.Fatalf("Compte absent de PlayerJoined : %+v", eventCandidate)
	}
	if candidate != (Account{Platform: "steam", ID: "123", Handle: "Nova"}) {
		t.Fatalf("Compte du match privé introuvable : %+v", candidate)
	}
	if stored.ID != "gamea" || stored.Goals != 2 || !stored.Won || stored.Mode != "Double 2v2" {
		t.Fatalf("Performance incorrecte : %+v", stored)
	}
}

func TestTelemetryConsensusAndMigration(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "league.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = store.change(func(d *Data) error {
		for _, id := range []string{"blue", "orange"} {
			u := newUser(id+"@example.org", id, "", "player")
			u.ID = id
			d.Users[id] = u
		}
		blue := d.Users["blue"]
		orange := d.Users["orange"]
		if err := linkAccount(d, blue, Action{Platform: "steam", ID: "101", Handle: "Nova"}); err != nil {
			return err
		}
		if err := linkAccount(d, blue, Action{Platform: "epic", ID: "B01", Handle: "Nova Epic"}); err != nil {
			return err
		}
		if len(blue.Accounts) != 2 || accountKey(blue.Game) != "epic:b01" {
			t.Fatal("Bascule de compte incorrecte")
		}
		if err := linkAccount(d, orange, Action{Platform: "xbl", ID: "202", Handle: "Drift"}); err != nil {
			return err
		}
		if linkAccount(d, orange, Action{Platform: "epic", ID: "B01", Handle: "Copie"}) == nil {
			t.Fatal("Compte réutilisé")
		}
		d.Queues["1v1"] = []QueueEntry{{"blue", now()}, {"orange", now()}}
		assemble(d, modes[0])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var match string
	proof := GameEvidence{GUID: "123456abcdef7890", Blue: []string{"epic:b01"}, Orange: []string{"xbl:202"}, Score: [2]int{3, 1}, Winner: 0}
	store.read(func(d Data) { match = activeMatch(d, "blue").ID })
	if err = store.change(func(d *Data) error { return observeRanked(d, "blue", match, proof) }); err != nil {
		t.Fatal(err)
	}
	store.read(func(d Data) {
		if d.Matches[match].Status != "open" || rating(d.Users["blue"], "1v1").Elo != 1000 {
			t.Error("Elo appliqué prématurément")
		}
	})
	if err = store.change(func(d *Data) error { return observeRanked(d, "orange", match, proof) }); err != nil {
		t.Fatal(err)
	}
	store.read(func(d Data) {
		if d.Matches[match].Status != "done" || d.Matches[match].EvidenceGUID != proof.GUID || rating(d.Users["blue"], "1v1").Elo != 1016 {
			t.Error("Résultat non crédité")
		}
	})
	if err = store.change(func(d *Data) error { return observeRanked(d, "orange", match, proof) }); err == nil {
		t.Fatal("Match crédité deux fois")
	}
}

func TestGameSignInAndLink(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "league.json"))
	if err != nil {
		t.Fatal(err)
	}
	api := newAPI(store, false, "https://ladder.example.org")
	token, err := api.saveProvider("epic", "0123456789abcdef0123456789abcdef", "Nova", "", "")
	if err != nil || len(token) != 43 {
		t.Fatal("Connexion Epic", err)
	}
	var uid string
	store.read(func(d Data) {
		uid = d.Sessions[hashToken(token)].User
		if uid == "" || d.Users[uid].Game.Platform != "epic" {
			t.Error("Compte Epic absent")
		}
	})
	token, err = api.saveProvider("steam", "76561198012345678", "Nova Steam", "", uid)
	if err != nil || token != "" {
		t.Fatal("Association Steam", err)
	}
	store.read(func(d Data) {
		if len(d.Users) != 1 || len(d.Users[uid].Accounts) != 2 || d.Users[uid].Game.ID != "76561198012345678" {
			t.Error("Association incorrecte")
		}
	})
	if _, err = api.saveProvider("steam", "76561198012345678", "Nova Steam", "", "intrus"); err == nil {
		t.Error("Compte dupliqué")
	}
	p := api.provider("steam")
	if p == nil || p.Authorize != "https://steamcommunity.com/openid/login" {
		t.Fatal("Point Steam incorrect")
	}
	wrong := map[string][]string{"openid.mode": {"id_res"}, "openid.claimed_id": {"https://steamcommunity.com/openid/id/76561198012345678"}}
	if _, err := api.verifySteam(context.Background(), p, wrong, "attendu"); err == nil {
		t.Error("Réponse Steam non signée acceptée")
	}
}

func TestOnlyFounderAssignsTitles(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "titles.json"))
	if err != nil {
		t.Fatal(err)
	}
	api := newAPI(store, true, "")
	mux := http.NewServeMux()
	api.route(mux)
	owner, mod := "", ""
	var modID string
	if err = store.change(func(d *Data) error {
		f := newUser("founder@example.org", "Fonda", "", "staff")
		d.Users[f.ID] = f
		if err := api.claimOwner(d, f, ""); err != nil {
			return err
		}
		m := newUser("staff@example.org", "Staff", "", "staff")
		d.Users[m.ID] = m
		modID = m.ID
		owner, mod = issue(d, f.ID), issue(d, m.ID)
		if api.claimOwner(d, m, "") == nil {
			t.Fatal("Un second Owner a été autorisé")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token, body string, want int) string {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s : %d, attendu %d : %s", path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	removedTitle := `{"action":"staff-title","user":"` + modID + `","title":"developer"}`
	request("POST", "/api/action", owner, removedTitle, 409)
	if got := request("GET", "/api/dashboard", mod, "", 200); strings.Contains(got, `"moderation"`) {
		t.Fatalf("Badge attribué automatiquement : %s", got)
	}

	support := `{"action":"staff-badge","user":"` + modID + `","kind":"support"}`
	request("POST", "/api/action", mod, support, 409)
	request("POST", "/api/action", owner, support, 200)
	if got := request("GET", "/api/dashboard", mod, "", 200); !strings.Contains(got, `"staff_badges":["support"]`) {
		t.Fatalf("Badges staff absents : %s", got)
	}

	request("POST", "/api/action", owner, `{"action":"staff-badge","user":"`+modID+`","kind":"direction"}`, 200)
	if got := request("GET", "/api/dashboard", mod, "", 200); !strings.Contains(got, `"staff_badges":["direction"]`) || !strings.Contains(got, `"role":"staff"`) {
		t.Fatalf("Badge direction ou rôle inchangé absent : %s", got)
	}
	request("POST", "/api/action", owner, `{"action":"staff-badge","user":"`+modID+`","kind":""}`, 200)
	if got := request("GET", "/api/dashboard", mod, "", 200); !strings.Contains(got, `"staff_badges":null`) {
		t.Fatalf("Le badge aurait dû être retiré : %s", got)
	}

	beta := `{"action":"staff-title","user":"` + modID + `","title":"beta-tester"}`
	request("POST", "/api/action", mod, beta, 409)
	request("POST", "/api/action", owner, beta, 200)
	if !strings.Contains(request("GET", "/api/dashboard", mod, "", 200), `"title":"beta-tester"`) {
		t.Fatal("Titre Bêta testeur absent")
	}

	request("GET", "/api/owner/players?q=Staff", mod, "", 403)
	request("GET", "/api/owner/players?q=Staff", owner, "", 200)
	request("POST", "/api/action", owner, `{"action":"staff-title","user":"`+modID+`","title":"owner"}`, 409)
	request("POST", "/api/action", owner, `{"action":"staff-title","user":"`+modID+`","title":""}`, 200)
}

func TestEventThemePermissionsAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ladder.json")
	store, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	if err := store.change(func(d *Data) error {
		for _, role := range []string{"staff", "admin", "player"} {
			user := newUser(role+"@example.org", role, "", role)
			d.Users[user.ID] = user
			tokens[role] = issue(d, user.ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	newAPI(store, true, "").route(mux)
	setTheme := func(role, theme string, expected int) {
		r := httptest.NewRequest("POST", "/api/action", strings.NewReader(`{"action":"staff-theme","kind":"`+theme+`"}`))
		r.Header.Set("Authorization", "Bearer "+tokens[role])
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s : %d %s", role, w.Code, w.Body)
		}
	}
	setTheme("staff", "winter", 409)
	setTheme("admin", "winter", 200)
	setTheme("admin", "invalid", 409)
	setTheme("player", "spring", 409)
	reopened, err := openStore(path)
	if err != nil || reopened.d.Theme != "winter" {
		t.Fatalf("Thème perdu : %v", err)
	}
	r := httptest.NewRequest("GET", "/api/dashboard", nil)
	r.Header.Set("Authorization", "Bearer "+tokens["player"])
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"theme":"winter"`) {
		t.Fatal(w.Body.String())
	}
}

func TestLocalGameAccountAndIni(t *testing.T) {
	input := "[General]\r\nKeep=1\r\n[TAGame.MatchStatsExporter_TA]\r\nPacketSendRate=0\r\nPort=49123\r\n"
	updated := statsINI(input)
	if !strings.Contains(updated, "PacketSendRate=2\r\nWebPort=49124") || !strings.Contains(updated, "Keep=1\r\n") || !strings.Contains(updated, "Port=49123") {
		t.Fatal(updated)
	}
	if statsINI(updated) != updated {
		t.Fatal("Configuration non idempotente")
	}
	for _, platform := range []string{"epic", "steam"} {
		player := GamePlayer{Name: "Nova", PrimaryID: platform + "|123|0"}
		bot := GamePlayer{Name: "Bot", PrimaryID: "Bot|9|0", TeamNum: 1}
		if got := soloGameAccount([]GamePlayer{bot, player}); got != (Account{Platform: platform, ID: "123", Handle: "Nova"}) {
			t.Fatal(got)
		}
		other := GamePlayer{Name: "Nova", PrimaryID: "Epic|456|0", TeamNum: 1}
		if got := soloGameAccount([]GamePlayer{player, other}); got.ID != "" {
			t.Fatal("Identification ambiguë", got)
		}
	}
}

type oauthTestTransport func(*http.Request) (*http.Response, error)

func (f oauthTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEpicTokenContractAndMultipleLinkedAccounts(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "prod.json"))
	if err != nil {
		t.Fatal(err)
	}
	api := newAPI(store, false, "https://ladder.example.org")
	t.Setenv("RL_EPIC_ID", "test-client")
	t.Setenv("RL_EPIC_SECRET", "test-secret")
	t.Setenv("RL_EPIC_DEPLOYMENT_ID", "")
	if api.provider("epic") != nil {
		t.Fatal("Epic activé sans déploiement")
	}
	t.Setenv("RL_EPIC_DEPLOYMENT_ID", "test-deployment")
	epic := api.provider("epic")
	if epic == nil {
		t.Fatal("Epic désactivé malgré la configuration")
	}
	original := oauthHTTP
	defer func() { oauthHTTP = original }()
	c := 0
	oauthHTTP = &http.Client{Transport: oauthTestTransport(func(r *http.Request) (*http.Response, error) {
		c++
		payload := ""
		switch r.URL.Path {
		case "/epic/oauth/v2/token":
			user, secret, ok := r.BasicAuth()
			if !ok || user != "test-client" || secret != "test-secret" {
				t.Error("Authentification Basic incorrecte")
			}
			if err := r.ParseForm(); err != nil || r.Form.Get("deployment_id") != "test-deployment" || r.Form.Get("scope") != "basic_profile" || r.Form.Get("redirect_uri") != "https://ladder.example.org/api/oauth/callback/epic" {
				t.Error("Requête EOS incomplète")
			}
			payload = `{"access_token":"fake-token"}`
		case "/epic/oauth/v2/userInfo":
			if r.Header.Get("Authorization") != "Bearer fake-token" {
				t.Error("Bearer absent")
			}
			payload = `{"sub":"abcdef00000123456789abcdef000000","preferred_username":"Nova"}`
		default:
			t.Errorf("URL inattendue : %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload)), Header: http.Header{}}, nil
	})}
	token, err := api.providerLogin(context.Background(), epic, "test-code", "")
	if err != nil || token == "" || c != 2 {
		t.Fatal("Connexion simulée", err)
	}
	var id string
	store.read(func(d Data) { id = d.Sessions[hashToken(token)].User })
	if _, err = api.saveProvider("steam", "76561198012345678", "NovaSteam", "", id); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/dashboard", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	api.dashboard(w, req)
	var profile struct {
		Profile struct {
			Accounts []Account
			Verified map[string]bool `json:"verified_accounts"`
		}
	}
	if json.Unmarshal(w.Body.Bytes(), &profile) != nil || len(profile.Profile.Accounts) != 2 ||
		!profile.Profile.Verified["steam:76561198012345678"] || !profile.Profile.Verified["epic:abcdef00000123456789abcdef000000"] {
		t.Fatal("Associations non conservées dans le profil")
	}
}

func TestSteamDirectUsesRocketLadderRealm(t *testing.T) {
	store, err := openStore(filepath.Join(t.TempDir(), "ladder.json"))
	if err != nil {
		t.Fatal(err)
	}
	api := newAPI(store, false, "https://ladder.example.org")
	req := httptest.NewRequest("POST", "/api/oauth/start", strings.NewReader(`{"provider":"steam"}`))
	out := httptest.NewRecorder()
	api.oauthStart(out, req)
	var response struct{ URL, Code string }
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &response) != nil || response.Code == "" {
		t.Fatal(out.Code, out.Body.String())
	}
	target, err := url.Parse(response.URL)
	if err != nil || target.Host != "steamcommunity.com" || target.Path != "/openid/login" {
		t.Fatal(response.URL)
	}
	if realm := target.Query().Get("openid.realm"); realm != "https://ladder.example.org" {
		t.Fatal(realm)
	}
	redirect := target.Query().Get("openid.return_to")
	if !strings.HasPrefix(redirect, "https://ladder.example.org/api/oauth/callback/steam?state=") {
		t.Fatal(redirect)
	}
}
