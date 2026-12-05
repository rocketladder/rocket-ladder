package main

import (
	"errors"
	"net/http"
	"sort"
	"strings"
)

type Friendship struct {
	From             string
	To               string
	Kind             string
	ReadFrom, ReadTo int64
}

type DirectMessage struct {
	ID   int64  `json:"id"`
	From string `json:"from"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

type MemberPresence struct {
	Game        string
	At          int64
	TypingTo    string
	TypingUntil int64
}

func friendPair(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + ":" + b
}

func friendOf(edge Friendship, id string) string {
	if edge.From == id {
		return edge.To
	}
	if edge.To == id {
		return edge.From
	}
	return ""
}

func (a *API) social(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	exactQuery := trim(r.URL.Query().Get("q"), 40)
	q := strings.ToLower(exactQuery)
	peer := r.URL.Query().Get("peer")
	result := map[string]any{}
	allowed := true
	a.Store.read(func(d Data) {
		if peer != "" {
			key := friendPair(id, peer)
			edge := d.Friends[key]
			if peer == id || edge.Kind != "accepted" {
				allowed = false
				return
			}
			result["messages"] = d.Direct[key]
			result["read"] = edge.ReadTo
			if edge.From == id {
				result["read"] = edge.ReadFrom
			}
			if other := d.Users[peer]; other != nil {
				result["avatar"] = effectiveAvatar(other)
				result["name"] = other.Name
			}
			a.presenceMu.Lock()
			p := a.presence[peer]
			result["typing"] = p.TypingTo == id && p.TypingUntil > now()
			a.presenceMu.Unlock()
			return
		}
		friends, incoming, outgoing, blocked, results := []map[string]any{}, []PublicUser{}, []PublicUser{}, []PublicUser{}, []PublicUser{}
		a.presenceMu.Lock()
		for _, edge := range d.Friends {
			other := friendOf(edge, id)
			u := d.Users[other]
			if u == nil {
				continue
			}
			switch edge.Kind {
			case "accepted":
				p := a.presence[other]
				online := p.At > now()-40
				game := ""
				if online && u.ShareGame {
					game = p.Game
				}
				friends = append(friends, map[string]any{"user": public(u), "online": online, "game": game})
			case "pending":
				if edge.To == id {
					incoming = append(incoming, public(u))
				} else {
					outgoing = append(outgoing, public(u))
				}
			case "blocked":
				if edge.From == id {
					blocked = append(blocked, public(u))
				}
			}
		}
		a.presenceMu.Unlock()
		sort.Slice(friends, func(i, j int) bool {
			if friends[i]["online"] != friends[j]["online"] {
				return friends[i]["online"].(bool)
			}
			return friends[i]["user"].(PublicUser).Name < friends[j]["user"].(PublicUser).Name
		})
		if len([]rune(q)) >= 2 {
			for uid, u := range d.Users {
				if uid == id || d.Friends[friendPair(id, uid)].Kind != "" || !(uid == exactQuery || d.Users[exactQuery] == nil && strings.Contains(strings.ToLower(u.Name), q)) {
					continue
				}
				results = append(results, public(u))
			}
			sort.Slice(results, func(i, j int) bool { return results[i].Name < results[j].Name })
			if len(results) > 25 {
				results = results[:25]
			}
		}
		result = map[string]any{"friends": friends, "incoming": incoming, "outgoing": outgoing, "blocked": blocked,
			"results": results, "share_game": d.Users[id].ShareGame, "local": a.Local}
	})
	if !allowed {
		problem(w, 403, "Cette conversation est réservée aux amis.")
		return
	}
	response(w, result)
}

func (a *API) heartbeat(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	var in struct{ Game string }
	if !decode(w, r, &in) {
		return
	}
	switch in.Game {
	case "", "open", "match":
	default:
		problem(w, 400, "Statut invalide.")
		return
	}
	a.presenceMu.Lock()
	if a.presence == nil {
		a.presence = make(map[string]MemberPresence)
	}
	current := now()
	if a.presenceCleanup < current-60 {
		for uid, p := range a.presence {
			if p.At <= current-40 {
				delete(a.presence, uid)
			}
		}
		a.presenceCleanup = current
	}
	p := a.presence[id]
	p.Game, p.At = in.Game, current
	a.presence[id] = p
	a.presenceMu.Unlock()
	response(w, map[string]bool{"ok": true})
}

func socialAction(d *Data, u *User, in Action) error {
	if in.Action == "social-privacy" {
		u.ShareGame = in.Live
		return nil
	}
	if in.User == u.ID || d.Users[in.User] == nil {
		return errors.New("Ce joueur est introuvable.")
	}
	key := friendPair(u.ID, in.User)
	edge := d.Friends[key]
	switch in.Action {
	case "friend-request":
		if edge.Kind != "" {
			return errors.New("Cette demande n’est pas disponible.")
		}
		active := 0
		for _, existing := range d.Friends {
			if existing.From == u.ID || (existing.To == u.ID && existing.Kind == "accepted") {
				active++
			}
		}
		if active >= 150 {
			return errors.New("Limite de demandes et d’amis atteinte.")
		}
		if d.Friends == nil {
			d.Friends = make(map[string]Friendship)
		}
		d.Friends[key] = Friendship{From: u.ID, To: in.User, Kind: "pending"}
	case "friend-accept":
		if edge.Kind != "pending" || edge.To != u.ID {
			return errors.New("Demande reçue introuvable.")
		}
		edge.Kind = "accepted"
		d.Friends[key] = edge
	case "friend-remove":
		if edge.Kind != "pending" && edge.Kind != "accepted" {
			return errors.New("Aucun lien à retirer.")
		}
		delete(d.Friends, key)
		delete(d.Direct, key)
	case "friend-block":
		if edge.Kind == "blocked" {
			return errors.New("Ce compte est déjà bloqué.")
		}
		if d.Friends == nil {
			d.Friends = make(map[string]Friendship)
		}
		d.Friends[key] = Friendship{From: u.ID, To: in.User, Kind: "blocked"}
		delete(d.Direct, key)
	case "friend-unblock":
		if edge.Kind != "blocked" || edge.From != u.ID {
			return errors.New("Aucun blocage à retirer.")
		}
		delete(d.Friends, key)
	case "direct-read":
		if edge.Kind != "accepted" {
			return errors.New("Cette conversation est réservée aux amis.")
		}
		history := d.Direct[key]
		if len(history) == 0 || in.MessageID <= 0 || in.MessageID > history[len(history)-1].ID {
			return errors.New("Ce message est introuvable.")
		}
		if edge.From == u.ID {
			edge.ReadFrom = max(edge.ReadFrom, in.MessageID)
		} else {
			edge.ReadTo = max(edge.ReadTo, in.MessageID)
		}
		d.Friends[key] = edge
	case "direct-message":
		if err := muteError(u); err != nil {
			return err
		}
		if edge.Kind != "accepted" {
			return errors.New("Seuls les amis peuvent s’envoyer des messages.")
		}
		text := trim(in.Text, 1000)
		if strings.TrimSpace(text) == "" {
			return errors.New("Écris un message.")
		}
		history := d.Direct[key]
		if len(history) > 0 {
			last := history[len(history)-1]
			if last.From == u.ID && last.At == now() {
				return errors.New("Attends une seconde avant de renvoyer un message.")
			}
		}
		if d.Direct == nil {
			d.Direct = make(map[string][]DirectMessage)
		}
		nextID := int64(1)
		if len(history) != 0 {
			nextID = history[len(history)-1].ID + 1
		}
		history = append(history, DirectMessage{ID: nextID, From: u.ID, Text: text, At: now()})
		if len(history) > 200 {
			history = history[len(history)-200:]
		}
		d.Direct[key] = history
	}
	return nil
}

func (a *API) publicProfile(w http.ResponseWriter, r *http.Request) {
	viewer := a.auth(r)
	if viewer == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	id := r.URL.Query().Get("id")
	var result map[string]any
	a.Store.read(func(d Data) {
		u := d.Users[id]
		edge := d.Friends[friendPair(viewer, id)]
		if u == nil || edge.Kind == "blocked" {
			return
		}
		relation := ""
		switch edge.Kind {
		case "pending":
			relation = "outgoing"
			if edge.To == viewer {
				relation = "incoming"
			}
		case "accepted":
			relation = "friend"
		}
		active := activeFounder(u)
		founderTitle := ""
		if active {
			founderTitle = u.Founder.Title
		}
		result = map[string]any{"user": public(u), "avatar": effectiveAvatar(u), "banner": effectiveBanner(u),
			"ratings": u.Ratings, "relation": relation, "founder_title": founderTitle}
		if active {
			result["pack_expires_at"] = u.Founder.ExpiresAt
			result["pack_plan"] = u.Founder.Plan
			result["avatar_style"] = u.Founder.Avatar
			result["banner_style"] = u.Founder.Banner
		}
	})
	if result == nil {
		problem(w, 404, "Ce profil est indisponible.")
		return
	}
	response(w, result)
}
