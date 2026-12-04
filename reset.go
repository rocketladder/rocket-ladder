package main

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
)

// Issuer distinguishes staff codes from legacy email codes in existing stores.
type PasswordReset struct {
	Digest  string
	Created int64
	Until   int64
	Issuer  string
}

func canResetAccount(actor, target *User) bool {
	if actor == nil || target == nil || actor.ID == target.ID {
		return false
	}
	switch actor.Role {
	case "owner":
		return target.Role != "owner"
	case "admin":
		return target.Role == "player" || target.Role == "staff"
	case "staff":
		return target.Role == "player"
	}
	return false
}

func startStaffReset(d *Data, actor, target *User, at int64) (string, error) {
	if !canResetAccount(actor, target) || target.Password == "" {
		return "", errors.New("Réinitialisation indisponible pour ce compte.")
	}
	if d.PasswordResets == nil {
		d.PasswordResets = make(map[string]PasswordReset)
	}
	code := secret(18)
	d.PasswordResets[target.ID] = PasswordReset{Digest: hashToken(code), Issuer: actor.ID, Created: at, Until: at + 900}
	return code, nil
}

func staffCodeValid(d Data, id, digest string, at int64) bool {
	entry := d.PasswordResets[id]
	return entry.Until > at && canResetAccount(d.Users[entry.Issuer], d.Users[id]) &&
		subtle.ConstantTimeCompare([]byte(entry.Digest), []byte(digest)) == 1
}

func completeStaffReset(d *Data, id, digest, saved string, at int64) error {
	if !staffCodeValid(*d, id, digest, at) {
		return errors.New("Identifiant ou code invalide, expiré ou déjà utilisé.")
	}
	d.Users[id].Password = saved
	delete(d.PasswordResets, id)
	for key, session := range d.Sessions {
		if session.User == id {
			delete(d.Sessions, key)
		}
	}
	return nil
}

func recoveryUnavailable(w http.ResponseWriter, _ *http.Request) {
	problem(w, http.StatusGone, "Récupération par e-mail bientôt disponible.")
}

func (a *API) confirmStaffReset(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Code, Password string }
	if !decode(w, r, &in) {
		return
	}
	if !a.authThrottle(r) {
		problem(w, 429, "Attends avant de réessayer.")
		return
	}
	id, code := strings.TrimSpace(in.ID), strings.TrimSpace(in.Code)
	if !accountPattern.MatchString(id) || len(code) != 24 || len(in.Password) < 8 || len(in.Password) > 128 {
		problem(w, 400, "Vérifie ton identifiant, ton code et ton nouveau mot de passe.")
		return
	}
	digest := hashToken(code)
	valid := false
	a.Store.read(func(d Data) { valid = staffCodeValid(d, id, digest, now()) })
	if !valid {
		problem(w, 409, "Identifiant ou code invalide, expiré ou déjà utilisé.")
		return
	}
	saved := password(in.Password)
	if err := a.Store.change(func(d *Data) error { return completeStaffReset(d, id, digest, saved, now()) }); err != nil {
		problem(w, 409, err.Error())
		return
	}
	response(w, map[string]bool{"ok": true})
}
