package main

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/gif"
	"math"
	"net"
	"net/http"
	"net/mail"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type API struct {
	presenceMu      sync.Mutex
	presence        map[string]MemberPresence
	presenceCleanup int64
	Store           *Store
	Local           bool
	Origin          string
	signup          sync.Mutex
	attempted       map[string]int64
	oauthMu         sync.Mutex
	oauth           map[string]*OAuthAttempt
}

func newAPI(s *Store, local bool, origin string) *API {
	return &API{Store: s, Local: local, Origin: strings.TrimRight(origin, "/"), attempted: map[string]int64{}, oauth: map[string]*OAuthAttempt{}}
}
func response(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, code int, s string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": s})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeLimit(w, r, v, 600000)
}

func decodeLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if json.NewDecoder(r.Body).Decode(v) != nil {
		problem(w, 400, "Requête invalide.")
		return false
	}
	return true
}
func passHash(password, salt string) string {
	v, err := pbkdf2.Key(sha256.New, password, []byte(salt), 310000, 32)
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(v)
}
func password(password string) string {
	salt := secret(18)
	return salt + ":" + passHash(password, salt)
}
func validPass(pass, saved string) bool {
	p := strings.SplitN(saved, ":", 2)
	if len(p) != 2 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(p[1]), []byte(passHash(pass, p[0]))) == 1
}
func issue(d *Data, user string) string {
	for key, v := range d.Sessions {
		if v.Until <= now() {
			delete(d.Sessions, key)
		}
	}
	key := secret(32)
	d.Sessions[hashToken(key)] = Session{user, now() + 30*86400}
	return key
}
func newUser(email, name, pass, role string) *User {
	return &User{ID: secret(12), Email: email, Name: name, Password: pass, Role: role, Ratings: map[string]Rating{}}
}
func (a *API) auth(r *http.Request) string {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(raw) != 43 {
		return ""
	}
	var user string
	a.Store.read(func(d Data) {
		s := d.Sessions[hashToken(raw)]
		if s.Until > now() && d.Users[s.User] != nil && !banned(d.Users[s.User]) {
			user = s.User
		}
	})
	return user
}
func (a *API) authThrottle(r *http.Request) bool {
	a.signup.Lock()
	defer a.signup.Unlock()
	key, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		key = r.RemoteAddr
	}
	if os.Getenv("RL_TRUST_PROXY") == "1" {
		if forwarded := net.ParseIP(r.Header.Get("X-RL-Client-IP")); forwarded != nil {
			key = forwarded.String()
		}
	}
	t := time.Now().UnixMilli()
	if a.attempted[key] > t-450 {
		return false
	}
	if len(a.attempted) > 10000 {
		for k, v := range a.attempted {
			if v < t-60000 {
				delete(a.attempted, k)
			}
		}
		if len(a.attempted) > 10000 {
			return false
		}
	}
	a.attempted[key] = t
	return true
}
func (a *API) route(m *http.ServeMux) {
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { response(w, map[string]bool{"ok": true}) })
	m.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		response(w, map[string]any{"local": a.Local, "google": a.provider("google") != nil,
			"facebook": a.provider("facebook") != nil, "epic": a.provider("epic") != nil,
			"steam": a.provider("steam") != nil})
	})
	m.HandleFunc("POST /api/login", a.login)
	m.HandleFunc("POST /api/password/request", recoveryUnavailable)
	m.HandleFunc("POST /api/password/confirm", recoveryUnavailable)
	m.HandleFunc("POST /api/password/staff-confirm", a.confirmStaffReset)
	m.HandleFunc("POST /api/oauth/start", a.oauthStart)
	m.HandleFunc("GET /api/oauth/callback/{provider}", a.oauthCallback)
	m.HandleFunc("POST /api/oauth/poll", a.oauthPoll)
	m.HandleFunc("GET /api/dashboard", a.dashboard)
	m.HandleFunc("GET /api/owner/players", a.ownerPlayers)
	m.HandleFunc("GET /api/staff/players", a.staffPlayers)
	m.HandleFunc("POST /api/action", a.action)
	m.HandleFunc("GET /api/social", a.social)
	m.HandleFunc("GET /api/social/profile", a.publicProfile)
	m.HandleFunc("GET /api/social/inbox", a.inbox)
	m.HandleFunc("GET /api/support", a.support)
	m.HandleFunc("GET /api/clip-entitlement", a.clipEntitlement)
	m.HandleFunc("POST /api/social/typing", a.typing)
	m.HandleFunc("POST /api/presence", a.heartbeat)
}
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email, Password, Name string
		Register              bool
	}
	if !decode(w, r, &in) {
		return
	}
	if !a.authThrottle(r) {
		problem(w, 429, "Attends avant de réessayer.")
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	parsed, err := mail.ParseAddress(in.Email)
	if err != nil || parsed.Address != in.Email || len(in.Email) > 254 || len(in.Password) > 128 || len(in.Password) < 8 {
		problem(w, 400, "Utilise une adresse valide et un mot de passe de 8 à 128 caractères.")
		return
	}
	var token string
	if in.Register {
		name := trim(in.Name, 24)
		if len([]rune(name)) < 2 {
			problem(w, 400, "Choisis un pseudo de 2 à 24 caractères.")
			return
		}
		pass := password(in.Password)
		err = a.Store.change(func(d *Data) error {
			for _, u := range d.Users {
				if u.Email == in.Email && u.Password != "" {
					return errors.New("Ce compte existe déjà.")
				}
			}
			role := "player"
			if a.Local && len(d.Users) == 0 {
				role = "owner"
			}
			u := newUser(in.Email, name, pass, role)
			if role == "owner" {
				u.Title = "owner"
			}
			d.Users[u.ID] = u
			token = issue(d, u.ID)
			return nil
		})
	} else {
		var userID, saved string
		a.Store.read(func(d Data) {
			for id, u := range d.Users {
				if u.Email == in.Email && u.Password != "" {
					userID, saved = id, u.Password
					break
				}
			}
		})
		if saved == "" {
			saved = "inactive-account-salt:dummy"
		}
		if !validPass(in.Password, saved) || userID == "" {
			problem(w, 401, "Adresse ou mot de passe incorrect.")
			return
		}
		err = a.Store.change(func(d *Data) error {
			u := d.Users[userID]
			if u == nil || u.Password != saved {
				return errors.New("Adresse ou mot de passe incorrect.")
			}
			if banned(u) {
				return errors.New("Ce compte est banni. Motif : " + u.BanReason)
			}
			token = issue(d, userID)
			return nil
		})
	}
	if err != nil {
		problem(w, 409, err.Error())
		return
	}
	response(w, map[string]string{"token": token})
}

type PublicUser struct {
	StaffBadges []string `json:"staff_badges,omitempty"`
	StaffBadge  string   `json:"staff_badge,omitempty"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	Title       string   `json:"title,omitempty"`
	CustomTitle string   `json:"custom_title,omitempty"`
	Founder     bool     `json:"founder,omitempty"`
}
type LadderRow struct {
	User PublicUser `json:"user"`
	Rating
}

func public(u *User) PublicUser {
	return PublicUser{ID: u.ID, Name: u.Name, Role: u.Role, Title: u.Title, CustomTitle: u.CustomTitle, Founder: activeFounder(u), StaffBadges: staffBadges(u), StaffBadge: u.StaffBadge}
}
func (a *API) dashboard(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	var result map[string]any
	a.Store.read(func(d Data) {
		u := d.Users[id]
		counts := map[string]int{}
		waiting := ""
		ladder := map[string][]LadderRow{}
		for _, m := range modes {
			for _, q := range d.Queues[m.ID] {
				if q.At < now()-900 {
					continue
				}
				counts[m.ID]++
				if q.User == id {
					waiting = m.ID
				}
			}
			for _, p := range d.Users {
				current, ok := p.Ratings[m.ID]
				if ok && current.Played > 0 {
					ladder[m.ID] = append(ladder[m.ID], LadderRow{public(p), current})
				}
			}
			sort.Slice(ladder[m.ID], func(i, j int) bool {
				x, y := ladder[m.ID][i], ladder[m.ID][j]
				if x.Elo != y.Elo {
					return x.Elo > y.Elo
				}
				return x.User.ID < y.User.ID
			})
			if len(ladder[m.ID]) > 50 {
				ladder[m.ID] = ladder[m.ID][:50]
			}
		}
		rooms := []any{}
		for uid, v := range d.Live {
			if p := d.Users[uid]; p != nil && p.Live && v.At > now()-25 {
				rooms = append(rooms, map[string]any{"player": public(p), "stats": v})
			}
		}
		disputes := []map[string]any{}
		if canModerate(u.Role) {
			for _, m := range d.Matches {
				if m.Status == "disputed" {
					disputes = append(disputes, map[string]any{"id": m.ID, "mode": m.Mode, "reports": m.Reports})
				}
			}
		}
		history := []map[string]any{}
		since := seasonStart()
		seasonWins, seasonPlayed, seasonBest := 0, 0, 0
		if since > 0 {
			for _, point := range u.Progress {
				if point.At >= since {
					seasonBest = max(seasonBest, point.Elo)
				}
			}
		}
		for _, match := range d.Matches {
			if match.Status == "done" && (contains(match.Blue, id) || contains(match.Orange, id)) {
				victory := contains(match.Blue, id) == (match.Result[0] > match.Result[1])
				if since > 0 && match.Created >= since {
					seasonPlayed++
					if victory {
						seasonWins++
					}
				}
				history = append(history, map[string]any{"mode": match.Mode, "at": match.Created, "score": match.Result, "won": victory, "source": match.Source})
			}
		}
		sort.Slice(history, func(i, j int) bool { return history[i]["at"].(int64) > history[j]["at"].(int64) })
		if len(history) > 50 {
			history = history[:50]
		}
		var current any
		if m := activeMatch(d, id); m != nil {
			count := [2]int{}
			for uid := range m.Evidence {
				if contains(m.Blue, uid) {
					count[0]++
				}
				if contains(m.Orange, uid) {
					count[1]++
				}
			}
			current = map[string]any{"id": m.ID, "mode": m.Mode, "blue": m.Blue, "orange": m.Orange, "status": m.Status, "lobby": m.Lobby, "password": m.Password, "evidence_count": count}
		}

		verified := map[string]bool{}
		for _, game := range u.Accounts {
			key := accountKey(game)
			if d.Subjects[key] == u.ID {
				verified[key] = true
			}
		}
		founders := map[string]bool{}
		chatStaff := map[string][]string{}
		for _, message := range d.Messages {
			if badges := staffBadges(d.Users[message.User]); len(badges) > 0 {
				chatStaff[message.User] = badges
			}
			if activeFounder(d.Users[message.User]) {
				founders[message.User] = true
			}
		}
		paymentURL := ""
		payments := map[string]string{}
		if !a.Local {
			paymentURL = paypalLink("RL_PAYPAL_URL")
			for plan, key := range map[string]string{"1m": "RL_PAYPAL_1M_URL", "3m": "RL_PAYPAL_3M_URL", "1y": "RL_PAYPAL_1Y_URL"} {
				payments[plan] = paypalLink(key)
				if payments[plan] == "" {
					payments[plan] = paymentURL
				}
			}
		}
		result = map[string]any{"paypal_url": paymentURL, "pack_payments": payments, "season_start": since, "season_recap": map[string]int{"wins": seasonWins, "played": seasonPlayed, "best_elo": seasonBest}, "chat_founders": founders, "chat_staff": chatStaff, "theme": d.Theme, "league_history": history, "disputes": disputes, "profile": map[string]any{"can_claim_direction": a.canClaimDirection(d, u), "staff_notices": u.StaffNotices, "mute_until": u.MuteUntil, "id": id, "name": u.Name, "role": u.Role, "title": u.Title, "custom_title": u.CustomTitle, "staff_badges": staffBadges(u), "founder": founderView(u), "game": u.Game, "accounts": u.Accounts, "archived_accounts": u.archivedAccountCards(), "verified_accounts": verified, "avatar": effectiveAvatar(u), "banner": effectiveBanner(u), "live": u.Live, "ratings": u.Ratings},
			"modes": modes, "counts": counts, "queue": waiting, "leaderboards": ladder, "match": current,
			"history": u.Performances, "progress": u.Progress, "messages": d.Messages, "live_players": rooms}
	})
	response(w, result)
}

type Action struct {
	Action, Mode, Name, Platform, ID, Handle, Text, Kind, Key, User string
	Avatar, Banner, Reply, Title, Plan                              string
	Evidence                                                        GameEvidence
	Live                                                            bool
	Blue, Orange                                                    int
	Minutes                                                         int
	MessageID                                                       int64
	Performance                                                     Performance
	LiveData                                                        LiveData
}

var accountPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func (a *API) action(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	var in Action
	if !decodeLimit(w, r, &in, 6<<20) {
		return
	}
	if (in.Action == "claim-owner" || in.Action == "staff-access-key") && !a.authThrottle(r) {
		problem(w, 429, "Attends avant de réessayer.")
		return
	}
	var resetCode string
	err := a.Store.change(func(d *Data) error {
		u := d.Users[id]
		session := d.Sessions[hashToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))]
		if u == nil || session.User != id || session.Until <= now() {
			return errors.New("Session expirée.")
		}
		if banned(u) {
			return errors.New("Ce compte est banni.")
		}
		switch in.Action {
		case "staff-sanction":
			return staffSanction(d, u, in)
		case "staff-profile":
			return staffEditProfile(d, u, in)
		case "support-open", "support-reply", "support-claim", "support-close", "support-reopen", "support-delete":
			return supportAction(d, u, in)
		case "social-privacy", "friend-request", "friend-accept", "friend-remove", "friend-block", "friend-unblock", "direct-message", "direct-read":
			return socialAction(d, u, in)
		case "logout":
			removeQueue(d, id)
			delete(d.Sessions, hashToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		case "profile":
			name := trim(in.Name, 24)
			if len([]rune(name)) < 2 {
				return errors.New("Pseudo trop court.")
			}
			u.Name = name
			u.Live = in.Live
			if !u.Live {
				delete(d.Live, id)
			}
			if in.Platform != "" {
				if err := linkAccount(d, u, in); err != nil {
					return err
				}
			}
		case "link-account", "detect-account", "confirm-game-account":
			if in.Action != "confirm-game-account" {
				key := accountKey(Account{Platform: strings.ToLower(in.Platform), ID: strings.ToLower(strings.TrimSpace(in.ID))})
				if _, archived := u.ArchivedAccounts[key]; archived {
					return errors.New("Compte archivé. Réassocie-le depuis ton profil pour retrouver son historique.")
				}
			}
			return linkAccount(d, u, in)
		case "restore-account":
			entry, ok := u.ArchivedAccounts[in.ID]
			if !ok {
				return errors.New("Compte archivé introuvable.")
			}
			account := entry.Account
			return linkAccount(d, u, Action{Platform: account.Platform, ID: account.ID, Handle: account.Handle})
		case "switch-account":
			key := in.ID
			for _, a := range u.Accounts {
				if accountKey(a) == key {
					u.Game = a
					return nil
				}
			}
			return errors.New("Compte de jeu introuvable.")
		case "remove-account":
			for j, a := range u.Accounts {
				if accountKey(a) == in.ID {
					if d.Subjects[in.ID] == id {
						other := u.Password != ""
						for key, uid := range d.Subjects {
							if uid == id && key != in.ID {
								other = true
								break
							}
						}
						if !other {
							return errors.New("Ajoute une autre méthode de connexion avant de retirer ce compte.")
						}
						delete(d.Subjects, in.ID)
					}
					u.archiveAccount(a)
					u.Accounts = append(u.Accounts[:j], u.Accounts[j+1:]...)
					if accountKey(u.Game) == in.ID {
						u.Game = Account{}
						if len(u.Accounts) > 0 {
							u.Game = u.Accounts[0]
						}
					}
					return nil
				}
			}
			return errors.New("Compte de jeu introuvable.")
		case "profile-media":
			var item string
			switch in.Kind {
			case "avatar":
				item = in.Avatar
			case "banner":
				item = in.Banner
			default:
				return errors.New("Image inconnue.")
			}
			if strings.HasPrefix(item, gifPrefix) {
				if !activeFounder(u) {
					return errors.New("Les GIF sont réservés au Pack Fondateur actif.")
				}
				if !validProfileGIF(item, in.Kind) {
					return errors.New("GIF invalide, trop lourd ou de dimensions trop grandes.")
				}
				if in.Kind == "avatar" {
					u.AvatarGIF = item
				} else {
					u.BannerGIF = item
				}
				return nil
			}
			if !validProfileImage(item, in.Kind) {
				return errors.New("Image trop volumineuse ou format incorrect.")
			}
			if in.Kind == "avatar" {
				u.Avatar, u.AvatarGIF = item, ""
			} else {
				u.Banner, u.BannerGIF = item, ""
			}
		case "game-evidence":
			return observeRanked(d, id, in.ID, in.Evidence)
		case "queue":
			mode, ok := modeOf(in.Mode)
			if !ok {
				return errors.New("Mode inconnu.")
			}
			if activeMatch(*d, id) != nil {
				return errors.New("Tu as déjà un match ouvert.")
			}
			removeQueue(d, id)
			d.Queues[mode.ID] = append(d.Queues[mode.ID], QueueEntry{id, now()})
			assemble(d, mode)
		case "leave":
			removeQueue(d, id)
		case "report":
			match := activeMatch(*d, id)
			if match == nil || match.ID != in.ID || in.Blue < 0 || in.Orange < 0 || in.Blue == in.Orange || in.Blue > 99 || in.Orange > 99 {
				return errors.New("Résultat invalide.")
			}
			side := ""
			if match.Blue[0] == id {
				side = "blue"
			} else if match.Orange[0] == id {
				side = "orange"
			}
			if side == "" {
				return errors.New("Seuls les deux capitaines déclarent le score.")
			}
			match.Reports[side] = [2]int{in.Blue, in.Orange}
			if len(match.Reports) == 2 {
				if match.Reports["blue"] == match.Reports["orange"] {
					if len(match.Evidence) > 0 {
						for _, e := range match.Evidence {
							if e.Score != match.Reports["blue"] {
								match.Status = "disputed"
								return nil
							}
						}
					}
					match.Source = "Déclaration des capitaines"
					rateMatch(d, match, match.Reports["blue"])
				} else {
					match.Status = "disputed"
				}
			}
		case "message":
			if err := muteError(u); err != nil {
				return err
			}
			text := trim(in.Text, 300)
			if text == "" {
				return errors.New("Écris un message.")
			}
			kind := "chat"
			if in.Kind == "lfg" {
				kind = "lfg"
				if _, ok := modeOf(in.Mode); !ok {
					return errors.New("Mode inconnu.")
				}
			}
			for i := len(d.Messages) - 1; i >= 0 && d.Messages[i].At >= now()-3; i-- {
				if d.Messages[i].User == id {
					return errors.New("Attends trois secondes entre deux messages.")
				}
			}
			reply := ""
			if in.Reply != "" && kind == "chat" {
				for _, m := range d.Messages {
					if m.ID == in.Reply && m.Kind == "chat" {
						reply = m.ID
						break
					}
				}
			}
			d.Messages = append(d.Messages, Message{ID: secret(8), User: id, Author: u.Name, Kind: kind, Text: text, Mode: in.Mode, Elo: rating(u, in.Mode).Elo, At: now(), Reply: reply})
			if len(d.Messages) > 500 {
				d.Messages = d.Messages[len(d.Messages)-500:]
			}
		case "delete-message":
			if !canModerate(u.Role) {
				return errors.New("Accès staff requis.")
			}
			for i, m := range d.Messages {
				if m.ID == in.ID {
					d.Messages = append(d.Messages[:i], d.Messages[i+1:]...)
					break
				}
			}
		case "resolve":
			if !canModerate(u.Role) {
				return errors.New("Accès staff requis.")
			}
			m := d.Matches[in.ID]
			if m == nil || m.Status != "disputed" || in.Blue < 0 || in.Orange < 0 || in.Blue == in.Orange || in.Blue > 99 || in.Orange > 99 {
				return errors.New("Litige ou score invalide.")
			}
			if contains(m.Blue, id) || contains(m.Orange, id) {
				return errors.New("Un autre arbitre doit traiter ce match.")
			}
			m.Source = "Arbitrage du staff"
			rateMatch(d, m, [2]int{in.Blue, in.Orange})
		case "cancel":
			if !canModerate(u.Role) {
				return errors.New("Accès staff requis.")
			}
			if m := d.Matches[in.ID]; m != nil && (m.Status == "disputed" || m.Status == "open") {
				m.Status = "cancelled"
			}
		case "founder-access", "appointment-admin", "founder-style", "founder-clip", "founder-event":
			return founderAction(d, u, in)
		case "admin":
			return errors.New("Les accès staff sont attribués par la Direction.")
		case "staff-access":
			return setStaffAccess(d, u, in)
		case "staff-access-key":
			if u.Role != "owner" {
				return errors.New("Seule la Direction peut utiliser la clé staff.")
			}
			key := os.Getenv("RL_STAFF_KEY")
			if len(key) < 16 || subtle.ConstantTimeCompare([]byte(key), []byte(in.Key)) != 1 {
				return errors.New("Clé de l’hébergeur invalide ou non configurée.")
			}
			in.Kind = "grant"
			return setStaffAccess(d, u, in)
		case "claim-owner":
			if err := a.claimOwner(d, u, in.Key); err != nil {
				return err
			}
		case "staff-password-reset":
			var err error
			resetCode, err = startStaffReset(d, u, d.Users[in.User], now())
			return err
		case "staff-theme":
			if !canManagePack(u.Role) {
				return errors.New("Ce réglage est réservé à l’Administration et à la Direction.")
			}
			switch in.Kind {
			case "normal", "winter", "halloween", "spring":
				d.Theme = in.Kind
			default:
				return errors.New("Thème inconnu.")
			}
		case "staff-badge":
			target := d.Users[in.User]
			if !canManagePack(u.Role) || !mayManage(u, target) {
				return errors.New("Tu ne peux pas modifier ce badge.")
			}
			if u.Role != "owner" && (in.Kind == "direction" || in.Kind == "administrator") {
				return errors.New("Badge réservé à la Direction.")
			}
			if !validStaffBadge(in.Kind) {
				return errors.New("Badge staff inconnu.")
			}
			target.StaffBadge = in.Kind
		case "staff-custom-title":
			other := d.Users[in.User]
			if !canManagePack(u.Role) || !mayManage(u, other) {
				return errors.New("Tu ne peux pas gérer les titres de ce profil.")
			}
			title := strings.TrimSpace(in.Title)
			if len([]rune(title)) > 40 || strings.ContainsAny(title, "\r\n\t") {
				return errors.New("Titre personnalisé limité à 40 caractères sur une ligne.")
			}
			other.CustomTitle = title
		case "staff-title":
			other := d.Users[in.User]
			if !canManagePack(u.Role) || !mayManage(u, other) {
				return errors.New("Tu ne peux pas gérer les titres de ce profil.")
			}
			if in.Title != "" && in.Title != "beta-tester" {
				return errors.New("Titre inconnu.")
			}
			other.Title = in.Title
		case "telemetry":
			p := in.Performance
			if p.ID == "" || len(p.ID) > 90 || p.At < now()-172800 || p.At > now()+60 || !reasonable(p) {
				return errors.New("Données de match invalides.")
			}
			for _, prior := range u.Performances {
				if prior.ID == p.ID && prior.Account == p.Account {
					return nil
				}
			}
			if p.Account != "" {
				authorized := false
				for _, account := range u.Accounts {
					authorized = authorized || accountKey(account) == p.Account
				}
				if !authorized {
					return errors.New("Compte de télémétrie inconnu.")
				}
			}
			p.Mode = trim(p.Mode, 25)
			u.recordPerformance(p)
		case "live":
			if !u.Live {
				return nil
			}
			v := in.LiveData
			if v.Goals < 0 || v.Goals > 99 || v.Saves < 0 || v.Saves > 500 || v.Score < 0 || v.Score > 100000 {
				return errors.New("Données live invalides.")
			}
			if old := d.Live[id]; old.At >= now()-2 {
				return nil
			}
			v.Mode = trim(v.Mode, 25)
			v.User = id
			v.At = now()
			d.Live[id] = v
		default:
			return errors.New("Action inconnue.")
		}
		return nil
	})
	if err != nil {
		problem(w, 409, err.Error())
		return
	}
	if resetCode != "" {
		response(w, map[string]string{"code": resetCode})
		return
	}
	response(w, map[string]bool{"ok": true})
}
func validPlatform(p string) bool {
	return p == "epic" || p == "steam" || p == "psn" || p == "xbl" || p == "switch"
}
func reasonable(p Performance) bool {
	if p.FinalScore != nil && (p.FinalScore[0] < 0 || p.FinalScore[0] > 999 || p.FinalScore[1] < 0 || p.FinalScore[1] > 999) {
		return false
	}
	for _, v := range []int{p.Goals, p.Shots, p.Saves, p.Assists} {
		if v < 0 || v > 500 {
			return false
		}
	}
	return p.Score >= 0 && p.Score <= 100000
}
func removeQueue(d *Data, id string) {
	for mode, q := range d.Queues {
		next := q[:0]
		for _, e := range q {
			if e.User != id {
				next = append(next, e)
			}
		}
		d.Queues[mode] = next
	}
}
func assemble(d *Data, mode Mode) {
	q := d.Queues[mode.ID][:0]
	for _, v := range d.Queues[mode.ID] {
		if v.At >= now()-900 {
			q = append(q, v)
		}
	}
	d.Queues[mode.ID] = q
	if len(q) < 2*mode.Size {
		return
	}
	batch := append([]QueueEntry(nil), q...)
	seed := q[0]
	sort.SliceStable(batch, func(i, j int) bool {
		return math.Abs(float64(rating(d.Users[batch[i].User], mode.ID).Elo-rating(d.Users[seed.User], mode.ID).Elo)) <
			math.Abs(float64(rating(d.Users[batch[j].User], mode.ID).Elo-rating(d.Users[seed.User], mode.ID).Elo))
	})
	batch = batch[:2*mode.Size]
	sort.SliceStable(batch, func(i, j int) bool {
		return rating(d.Users[batch[i].User], mode.ID).Elo > rating(d.Users[batch[j].User], mode.ID).Elo
	})
	m := &Match{ID: secret(7), Mode: mode.ID, Lobby: "RL-" + secret(4), Password: secret(7), Created: now(), Status: "open", Reports: map[string][2]int{}, Accounts: map[string]string{}}
	for i, e := range batch {
		m.Accounts[e.User] = accountKey(d.Users[e.User].Game)
		if i%4 == 0 || i%4 == 3 {
			m.Blue = append(m.Blue, e.User)
		} else {
			m.Orange = append(m.Orange, e.User)
		}
		removeQueue(d, e.User)
	}
	d.Matches[m.ID] = m
}
func rateMatch(d *Data, m *Match, score [2]int) {
	if m.Status == "done" {
		return
	}
	avg := func(xs []string) float64 {
		var n float64
		for _, id := range xs {
			n += float64(rating(d.Users[id], m.Mode).Elo)
		}
		return n / float64(len(xs))
	}
	expected := 1 / (1 + math.Pow(10, (avg(m.Orange)-avg(m.Blue))/400))
	result := 0.0
	if score[0] > score[1] {
		result = 1
	}
	delta := int(math.Round(32 * (result - expected)))
	for i, side := range [][]string{m.Blue, m.Orange} {
		for _, id := range side {
			u := d.Users[id]
			r := rating(u, m.Mode)
			r.Played++
			if i == 0 {
				r.Elo += delta
			} else {
				r.Elo -= delta
			}
			if (i == 0 && result == 1) || (i == 1 && result == 0) {
				r.Wins++
			}
			u.Ratings[m.Mode] = r
			u.Progress = append(u.Progress, Point{now(), m.Mode, r.Elo})
			if len(u.Progress) > 1500 {
				u.Progress = u.Progress[len(u.Progress)-1500:]
			}
		}
	}
	m.Status = "done"
	m.Result = score
}

func linkAccount(d *Data, u *User, in Action) error {
	platform := strings.ToLower(in.Platform)
	uid := strings.ToLower(strings.TrimSpace(in.ID))
	name := trim(in.Handle, 48)
	if !validPlatform(platform) || !accountPattern.MatchString(uid) || name == "" {
		return errors.New("Indique la plateforme, le pseudo et l’identifiant du compte.")
	}
	account := Account{platform, uid, name}
	key := accountKey(account)
	for _, player := range d.Users {
		if player.ID == u.ID {
			continue
		}
		for _, a := range player.Accounts {
			if accountKey(a) == key {
				return errors.New("Ce compte est déjà lié à un autre profil.")
			}
		}
	}
	for j, a := range u.Accounts {
		if accountKey(a) == key {
			u.Accounts[j] = account
			u.Game = account
			u.restoreAccountHistory(key)
			return nil
		}
	}
	if len(u.Accounts) >= 8 {
		return errors.New("Maximum huit comptes par profil.")
	}
	u.Accounts = append(u.Accounts, account)
	u.Game = account
	u.restoreAccountHistory(key)
	return nil
}
func validProfileImage(image, kind string) bool {
	if image == "" {
		return true
	}
	const prefix = "data:image/jpeg;base64,"
	if !strings.HasPrefix(image, prefix) {
		return false
	}
	max := 80_000
	if kind == "banner" {
		max = 240_000
	}
	if len(image) > max {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(image, prefix))
	return err == nil && len(raw) > 4 && bytes.Equal(raw[:3], []byte{0xff, 0xd8, 0xff}) && bytes.Equal(raw[len(raw)-2:], []byte{0xff, 0xd9})
}

const gifPrefix = "data:image/gif;base64,"

func validProfileGIF(item, kind string) bool {
	encoded, ok := strings.CutPrefix(item, gifPrefix)
	limit, width, height := 4<<20, 2560, 1440
	if kind == "avatar" {
		limit, width, height = 2<<20, 1024, 1024
	}
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) < 14 || len(raw) > limit || raw[len(raw)-1] != 0x3b {
		return false
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > width || cfg.Height > height {
		return false
	}
	_, err = gif.Decode(bytes.NewReader(raw))
	return err == nil
}

func effectiveAvatar(u *User) string {
	if activeFounder(u) && u.AvatarGIF != "" {
		return u.AvatarGIF
	}
	return u.Avatar
}

func effectiveBanner(u *User) string {
	if activeFounder(u) && u.BannerGIF != "" {
		return u.BannerGIF
	}
	return u.Banner
}

func (a *API) clipEntitlement(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, http.StatusUnauthorized, "Session expirée.")
		return
	}
	var active bool
	var expires int64
	a.Store.read(func(d Data) {
		if u := d.Users[id]; activeFounder(u) && !banned(u) {
			active, expires = true, u.Founder.ExpiresAt
		}
	})
	response(w, map[string]any{"active": active, "expires_at": expires})
}
