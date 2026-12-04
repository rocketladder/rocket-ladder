package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type Provider struct{ Name, Key, Secret, Authorize, Exchange, Profile, Scope, Deployment string }
type OAuthAttempt struct {
	Provider, State, Token, Error string
	Until                         int64
	Working                       bool
	LinkUser                      string
	LinkSession                   string
	Linked                        bool
}

var oauthHTTP = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (a *API) provider(name string) *Provider {
	origin, err := url.Parse(a.Origin)
	if err != nil || origin.Scheme != "https" || origin.Host == "" || origin.RawQuery != "" || origin.User != nil {
		return nil
	}
	switch name {
	case "epic":
		id, key, deployment := strings.TrimSpace(os.Getenv("RL_EPIC_ID")), strings.TrimSpace(os.Getenv("RL_EPIC_SECRET")), strings.TrimSpace(os.Getenv("RL_EPIC_DEPLOYMENT_ID"))
		if id != "" && key != "" && deployment != "" {
			return &Provider{name, id, key, "https://www.epicgames.com/id/authorize",
				"https://api.epicgames.dev/epic/oauth/v2/token", "https://api.epicgames.dev/epic/oauth/v2/userInfo", "basic_profile", deployment}
		}
	case "steam":
		return &Provider{Name: name, Authorize: "https://steamcommunity.com/openid/login"}
	case "google":
		id, key := os.Getenv("RL_GOOGLE_ID"), os.Getenv("RL_GOOGLE_SECRET")
		if id != "" && key != "" {
			return &Provider{name, id, key, "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", "https://openidconnect.googleapis.com/v1/userinfo", "openid profile email", ""}
		}
	case "facebook":
		id, key := os.Getenv("RL_FACEBOOK_ID"), os.Getenv("RL_FACEBOOK_SECRET")
		if id != "" && key != "" {
			return &Provider{name, id, key, "https://www.facebook.com/v24.0/dialog/oauth", "https://graph.facebook.com/v24.0/oauth/access_token", "https://graph.facebook.com/v24.0/me?fields=id,name,email", "public_profile,email", ""}
		}
	}
	return nil
}
func (a *API) redirect(p *Provider) string { return a.Origin + "/api/oauth/callback/" + p.Name }
func (a *API) oauthStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider string
		Link     bool
	}
	if !decode(w, r, &in) {
		return
	}
	p := a.provider(in.Provider)
	if p == nil {
		message := "Ce fournisseur n’est pas activé sur ce serveur Rocket Ladder."
		if in.Provider == "epic" {
			message = "Connexion Epic indisponible sur ce serveur. L’hébergeur doit renseigner RL_PUBLIC_URL, RL_EPIC_ID, RL_EPIC_SECRET et RL_EPIC_DEPLOYMENT_ID."
		}
		if in.Provider == "steam" {
			message = "Connexion Steam indisponible sur ce serveur. L’hébergeur doit renseigner RL_PUBLIC_URL."
		}
		problem(w, 503, message)
		return
	}
	if !a.authThrottle(r) {
		problem(w, 429, "Attends avant de réessayer.")
		return
	}
	linked := ""
	if in.Link {
		linked = a.auth(r)
		if linked == "" {
			problem(w, 401, "Connecte-toi à Rocket Ladder avant de lier un compte.")
			return
		}
		if p.Name != "epic" && p.Name != "steam" {
			problem(w, 400, "Cette plateforme ne peut pas être liée comme compte de jeu.")
			return
		}
	}
	key, state := secret(32), secret(30)
	a.oauthMu.Lock()
	for k, v := range a.oauth {
		if v.Until < now() {
			delete(a.oauth, k)
		}
	}
	if len(a.oauth) > 3000 {
		a.oauthMu.Unlock()
		problem(w, 429, "Trop de tentatives de connexion.")
		return
	}
	a.oauth[hashToken(key)] = &OAuthAttempt{Provider: p.Name, State: state, Until: now() + 600, LinkUser: linked, LinkSession: hashToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))}
	a.oauthMu.Unlock()
	params := url.Values{"client_id": {p.Key}, "response_type": {"code"}, "redirect_uri": {a.redirect(p)}, "state": {state}, "scope": {p.Scope}}
	if p.Name == "steam" {
		const selector = "http://specs.openid.net/auth/2.0/identifier_select"
		params = url.Values{"openid.ns": {"http://specs.openid.net/auth/2.0"}, "openid.mode": {"checkid_setup"},
			"openid.return_to": {a.redirect(p) + "?state=" + state}, "openid.realm": {a.Origin},
			"openid.identity": {selector}, "openid.claimed_id": {selector}}
	}
	response(w, map[string]string{"url": p.Authorize + "?" + params.Encode(), "code": key})
}
func (a *API) oauthCallback(w http.ResponseWriter, r *http.Request) {
	p := a.provider(r.PathValue("provider"))
	if p == nil {
		http.Error(w, "Fournisseur indisponible.", 404)
		return
	}
	params := r.URL.Query()
	if len(params.Get("state")) < 20 {
		http.Error(w, "Session d’autorisation invalide.", 400)
		return
	}
	var attempt *OAuthAttempt
	a.oauthMu.Lock()
	for _, v := range a.oauth {
		if v.State == params.Get("state") && v.Provider == p.Name && v.Until >= now() && !v.Working {
			attempt = v
			v.Working = true
			break
		}
	}
	a.oauthMu.Unlock()
	if attempt == nil {
		http.Error(w, "Session d’autorisation invalide ou expirée.", 400)
		return
	}
	if attempt.LinkUser != "" {
		stillLinked := false
		a.Store.read(func(d Data) {
			session := d.Sessions[attempt.LinkSession]
			stillLinked = session.User == attempt.LinkUser && session.Until > now()
		})
		if !stillLinked {
			a.oauthMu.Lock()
			attempt.Error = "Ta session Rocket Ladder a expiré. Reconnecte-toi puis relance la liaison."
			a.oauthMu.Unlock()
			http.Error(w, "Session Rocket Ladder expirée.", 401)
			return
		}
	}
	var token string
	var err error
	if p.Name == "steam" {
		var steamID string
		steamID, err = a.verifySteam(r.Context(), p, params, attempt.State)
		if err == nil {
			token, err = a.saveProvider(p.Name, steamID, "Steam "+steamID[len(steamID)-4:], "", attempt.LinkUser)
		}
	} else if params.Get("code") == "" {
		err = errors.New("La connexion a été annulée.")
	} else {
		token, err = a.providerLogin(r.Context(), p, params.Get("code"), attempt.LinkUser)
	}
	a.oauthMu.Lock()
	attempt.Token = token
	attempt.Linked = err == nil && attempt.LinkUser != ""
	if err != nil {
		attempt.Error = "Connexion refusée ou interrompue. Réessaie depuis l’application."
	}
	a.oauthMu.Unlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		_, _ = w.Write([]byte("Connexion interrompue. Retourne dans Rocket Ladder."))
		return
	}
	_, _ = w.Write([]byte("Compte connecté. Tu peux revenir dans Rocket Ladder."))
}
func (a *API) providerLogin(ctx context.Context, p *Provider, code, linkUser string) (string, error) {
	values := url.Values{"grant_type": {"authorization_code"}, "client_id": {p.Key}, "client_secret": {p.Secret}, "redirect_uri": {a.redirect(p)}, "code": {code}}
	if p.Name == "epic" {
		values.Del("client_id")
		values.Del("client_secret")
		values.Set("deployment_id", p.Deployment)
		values.Set("scope", p.Scope)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.Exchange, strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if p.Name == "epic" {
		req.SetBasicAuth(p.Key, p.Secret)
	}
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return "", err
	}
	var exchanged struct {
		Access string `json:"access_token"`
	}
	err = json.NewDecoder(res.Body).Decode(&exchanged)
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || exchanged.Access == "" {
		return "", errors.New("Échange refusé.")
	}
	req, err = http.NewRequestWithContext(ctx, "GET", p.Profile, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+exchanged.Access)
	res, err = oauthHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var profile struct {
		ID, Sub, Name, Email string
		Preferred            string `json:"preferred_username"`
		Display              string `json:"displayName"`
	}
	if json.NewDecoder(res.Body).Decode(&profile) != nil || res.StatusCode != 200 {
		return "", errors.New("Profil externe indisponible.")
	}
	subject := profile.Sub
	if subject == "" {
		subject = profile.ID
	}
	if subject == "" || len(subject) > 150 {
		return "", errors.New("Identifiant externe invalide.")
	}
	name := profile.Name
	if profile.Preferred != "" {
		name = profile.Preferred
	}
	if profile.Display != "" {
		name = profile.Display
	}
	return a.saveProvider(p.Name, subject, name, profile.Email, linkUser)
}

func (a *API) saveProvider(provider, subject, name, email, linkUser string) (string, error) {
	if provider == "epic" {
		subject = strings.ToLower(subject)
	}
	var token string
	err := a.Store.change(func(d *Data) error {
		key := provider + ":" + subject
		uid := d.Subjects[key]
		if linkUser != "" {
			if uid != "" && uid != linkUser {
				return errors.New("Ce compte est déjà lié à un autre profil.")
			}
			if d.Users[linkUser] == nil {
				return errors.New("Profil Rocket Ladder introuvable.")
			}
			uid = linkUser
		} else if uid == "" {
			name = trim(name, 24)
			if name == "" {
				name = "Joueur Rocket Ladder"
			}
			person := newUser(strings.ToLower(trim(email, 254)), name, "", "player")
			d.Users[person.ID] = person
			uid = person.ID
		}
		if banned(d.Users[uid]) {
			return errors.New("Ce compte est banni.")
		}
		if provider == "epic" || provider == "steam" {
			if name == "" {
				name = d.Users[uid].Name
			}
			if err := linkAccount(d, d.Users[uid], Action{Platform: provider, ID: subject, Handle: name}); err != nil {
				return err
			}
		}
		d.Subjects[key] = uid
		if linkUser == "" {
			token = issue(d, uid)
		}
		return nil
	})
	return token, err
}

var steamClaim = regexp.MustCompile(`^https?://steamcommunity\.com/openid/id/([0-9]{17})$`)

func (a *API) verifySteam(ctx context.Context, p *Provider, params url.Values, state string) (string, error) {
	expected := a.redirect(p) + "?state=" + state
	claimed := params.Get("openid.claimed_id")
	uid := steamClaim.FindStringSubmatch(claimed)
	if params.Get("openid.mode") != "id_res" || params.Get("openid.return_to") != expected ||
		params.Get("openid.op_endpoint") != p.Authorize || params.Get("openid.identity") != claimed || len(uid) != 2 ||
		params.Get("openid.ns") != "http://specs.openid.net/auth/2.0" {
		return "", errors.New("Réponse Steam invalide.")
	}
	signed := "," + params.Get("openid.signed") + ","
	for _, key := range []string{"op_endpoint", "claimed_id", "identity", "return_to", "response_nonce"} {
		if !strings.Contains(signed, ","+key+",") {
			return "", errors.New("Réponse Steam non signée.")
		}
	}
	verification := url.Values{}
	for key, values := range params {
		if strings.HasPrefix(key, "openid.") && len(values) == 1 {
			verification.Set(key, values[0])
		}
	}
	verification.Set("openid.mode", "check_authentication")
	req, err := http.NewRequestWithContext(ctx, "POST", p.Authorize, strings.NewReader(verification.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil || res.StatusCode != 200 {
		return "", errors.New("Vérification Steam indisponible.")
	}
	for _, line := range strings.Split(string(body), "\n") {
		if strings.TrimSpace(line) == "is_valid:true" {
			return uid[1], nil
		}
	}
	return "", errors.New("Steam a refusé la preuve.")
}

func (a *API) oauthPoll(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if !decode(w, r, &in) {
		return
	}
	a.oauthMu.Lock()
	defer a.oauthMu.Unlock()
	key := hashToken(in.Code)
	v := a.oauth[key]
	if v == nil || v.Until < now() {
		problem(w, 401, "Connexion expirée.")
		return
	}
	if v.Error != "" {
		delete(a.oauth, key)
		problem(w, 409, v.Error)
		return
	}
	if v.Linked {
		delete(a.oauth, key)
		response(w, map[string]bool{"linked": true})
		return
	}
	if v.Token != "" {
		delete(a.oauth, key)
		response(w, map[string]string{"token": v.Token})
		return
	}
	response(w, map[string]bool{"pending": true})
}
