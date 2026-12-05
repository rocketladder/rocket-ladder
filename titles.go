package main

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
)

func canModerate(role string) bool { return role == "staff" || canManagePack(role) }

func staffBadges(u *User) []string {
	if u == nil || !validStaffBadge(u.StaffBadge) || u.StaffBadge == "" {
		return nil
	}
	return []string{u.StaffBadge}
}

func validStaffBadge(id string) bool {
	switch id {
	case "", "direction", "administrator", "developer", "support", "moderation":
		return true
	default:
		return false
	}
}

func (a *API) canClaimDirection(d Data, user *User) bool {
	for _, other := range d.Users {
		if other.Role == "owner" {
			return false
		}
	}
	if a.Local && os.Getenv("RL_OWNER_KEY") == "" {
		if user.Role != "staff" {
			return false
		}
		for _, other := range d.Users {
			if other != user && other.Role == "staff" {
				return false
			}
		}
		return true
	}
	return len(os.Getenv("RL_OWNER_KEY")) >= 16 && strings.TrimSpace(os.Getenv("RL_DIRECTION_ACCOUNT_ID")) == user.ID && user.ID != ""
}

func (a *API) claimOwner(d *Data, user *User, key string) error {
	if !a.canClaimDirection(*d, user) {
		return errors.New("L’activation Direction est indisponible pour ce compte.")
	}
	expected := os.Getenv("RL_OWNER_KEY")
	if subtle.ConstantTimeCompare([]byte(key), []byte(expected)) != 1 {
		return errors.New("Clé fondateur invalide.")
	}
	user.Role = "owner"
	user.Title = "owner"
	return nil
}

func setStaffAccess(d *Data, actor *User, in Action) error {
	target := d.Users[in.User]
	if !canManagePack(actor.Role) || !mayManage(actor, target) {
		return errors.New("Tu ne peux pas modifier ce rôle.")
	}
	switch in.Kind {
	case "grant", "staff":
		target.Role = "staff"
	case "support":
		target.Role = "support"
	case "admin":
		if actor.Role != "owner" {
			return errors.New("Seule la Direction peut nommer un administrateur.")
		}
		target.Role = "admin"
	case "revoke", "player":
		target.Role = "player"
	default:
		return errors.New("Accès staff invalide.")
	}
	return nil
}

func (a *API) ownerPlayers(w http.ResponseWriter, r *http.Request) {
	a.searchPlayers(w, r, canManagePack)
}

func (a *API) staffPlayers(w http.ResponseWriter, r *http.Request) {
	a.searchPlayers(w, r, canModerate)
}

func (a *API) searchPlayers(w http.ResponseWriter, r *http.Request, permitted func(string) bool) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	query := trim(r.URL.Query().Get("q"), 70)
	type staffResult struct {
		PublicUser
		BanUntil      int64         `json:"ban_until"`
		MuteUntil     int64         `json:"mute_until"`
		Notices       []StaffNotice `json:"notices,omitempty"`
		PackPlan      string        `json:"pack_plan,omitempty"`
		PackExpiresAt int64         `json:"pack_expires_at,omitempty"`
	}
	entries := []staffResult{}
	allowed := false
	a.Store.read(func(d Data) {
		owner := d.Users[id]
		if owner == nil || !permitted(owner.Role) {
			return
		}
		allowed = true
		result := func(u *User) staffResult {
			item := staffResult{PublicUser: public(u), BanUntil: u.BanUntil, MuteUntil: u.MuteUntil, Notices: u.StaffNotices}
			if canManagePack(owner.Role) {
				item.PackPlan, item.PackExpiresAt = u.Founder.Plan, u.Founder.ExpiresAt
			}
			return item
		}
		if exact := d.Users[query]; exact != nil {
			entries = append(entries, result(exact))
			return
		}
		if query == "" && !canManagePack(owner.Role) {
			return
		}
		for _, u := range d.Users {
			if strings.Contains(strings.ToLower(u.Name), strings.ToLower(query)) {
				entries = append(entries, result(u))
			}
		}
	})
	if !allowed {
		problem(w, 403, "Accès staff requis.")
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if a == b {
			return entries[i].ID < entries[j].ID
		}
		return a < b
	})
	if len(entries) > 50 {
		entries = entries[:50]
	}
	response(w, entries)
}
