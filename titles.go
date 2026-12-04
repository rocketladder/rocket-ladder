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
	if actor.Role != "owner" {
		return errors.New("Seule la Direction peut modifier les accès staff.")
	}
	target := d.Users[in.User]
	if target == nil || target.Role == "owner" {
		return errors.New("Ce rôle ne peut pas être modifié.")
	}
	switch in.Kind {
	case "grant":
		if target.Role != "player" && target.Role != "staff" {
			return errors.New("Ce compte dispose déjà d’un accès administrateur.")
		}
		target.Role = "staff"
	case "revoke":
		if target.Role != "staff" {
			return errors.New("Ce compte n’a pas un accès staff simple.")
		}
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
	entries := []PublicUser{}
	allowed := false
	a.Store.read(func(d Data) {
		owner := d.Users[id]
		if owner == nil || !permitted(owner.Role) {
			return
		}
		allowed = true
		if exact := d.Users[query]; exact != nil {
			entries = append(entries, public(exact))
			return
		}
		if query == "" && !canManagePack(owner.Role) {
			return
		}
		for _, u := range d.Users {
			if strings.Contains(strings.ToLower(u.Name), strings.ToLower(query)) {
				entries = append(entries, public(u))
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
