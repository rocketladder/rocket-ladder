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

func (a *API) claimOwner(d *Data, user *User, key string) error {
	for _, other := range d.Users {
		if other.Role == "owner" {
			return errors.New("Un fondateur est déjà configuré.")
		}
	}
	expected := os.Getenv("RL_OWNER_KEY")
	if a.Local && expected == "" {
		if user.Role != "staff" {
			return errors.New("Seul le staff local existant peut devenir fondateur.")
		}
		existing := 0
		for _, other := range d.Users {
			if other.Role == "staff" {
				existing++
			}
		}
		if existing != 1 {
			return errors.New("Cette base a plusieurs staffs. Récupère l’accès via l’hébergeur.")
		}
	} else {
		if len(expected) < 16 || subtle.ConstantTimeCompare([]byte(key), []byte(expected)) != 1 {
			return errors.New("Clé fondateur invalide ou non configurée.")
		}
	}
	user.Role = "owner"
	user.Title = "owner"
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
