package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"
)

type PasswordReset struct {
	Digest  string
	Created int64
	Until   int64
}

func resetEmail(raw string) string {
	address := strings.ToLower(strings.TrimSpace(raw))
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || len(address) > 254 {
		return ""
	}
	return address
}

func resetAccount(d Data, email string) *User {
	for _, u := range d.Users {
		if u.Email == email && u.Password != "" {
			return u
		}
	}
	return nil
}

func prepareReset(d *Data, email string, at int64) (string, error) {
	u := resetAccount(*d, email)
	if u == nil || d.PasswordResets[u.ID].Created > at-120 {
		return "", nil
	}
	for id, pending := range d.PasswordResets {
		if pending.Until <= at {
			delete(d.PasswordResets, id)
		}
	}
	if d.PasswordResets == nil {
		d.PasswordResets = make(map[string]PasswordReset)
	}
	code := secret(18)
	d.PasswordResets[u.ID] = PasswordReset{Digest: hashToken(code), Created: at, Until: at + 900}
	return code, nil
}

func completeReset(d *Data, email, digest, newPassword string, at int64) error {
	u := resetAccount(*d, email)
	if u == nil {
		return errors.New("Code invalide, expiré ou déjà utilisé.")
	}
	entry := d.PasswordResets[u.ID]
	if entry.Until <= at || entry.Digest != digest {
		return errors.New("Code invalide, expiré ou déjà utilisé.")
	}
	u.Password = newPassword
	delete(d.PasswordResets, u.ID)
	for id, session := range d.Sessions {
		if session.User == u.ID {
			delete(d.Sessions, id)
		}
	}
	return nil
}

var resetMailHTTP = &http.Client{Timeout: 9 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func resetMailer() (string, string) {
	key := strings.TrimSpace(os.Getenv("RL_RESEND_KEY"))
	from := strings.TrimSpace(os.Getenv("RL_RESET_FROM"))
	_, err := mail.ParseAddress(from)
	if key == "" || err != nil {
		return "", ""
	}
	return key, from
}

func sendResetMail(key, from, email, code string) error {
	body, err := json.Marshal(map[string]any{
		"from": from, "to": []string{email}, "subject": "Rocket Ladder · Réinitialiser ton mot de passe",
		"text": "Entre ce code dans Rocket Ladder, rubrique Mot de passe oublié :\n\n" + code + "\n\nIl expire après 15 minutes et ne fonctionne qu’une fois. Si tu n’as pas demandé ce code, ignore ce message.",
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := resetMailHTTP.Do(req)
	if err != nil {
		return errors.New("fournisseur e-mail injoignable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("fournisseur e-mail : HTTP %d", resp.StatusCode)
	}
	return nil
}

var resetMailSlots = make(chan struct{}, 10)

func (a *API) requestReset(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email string }
	if !decode(w, r, &in) {
		return
	}
	if !a.authThrottle(r) {
		problem(w, 429, "Attends avant de réessayer.")
		return
	}
	key, from := resetMailer()
	if a.Local || key == "" {
		problem(w, 503, "La récupération par e-mail n’est pas encore configurée.")
		return
	}
	email := resetEmail(in.Email)
	if email == "" {
		problem(w, 400, "Entre une adresse e-mail valide.")
		return
	}
	select {
	case resetMailSlots <- struct{}{}:
	default:
		problem(w, 429, "Trop de demandes. Réessaie dans un instant.")
		return
	}
	var code string
	err := a.Store.change(func(d *Data) error {
		var err error
		code, err = prepareReset(d, email, now())
		return err
	})
	if err != nil {
		<-resetMailSlots
		problem(w, 500, "La demande n’a pas pu être enregistrée.")
		return
	}
	go func() {
		defer func() { <-resetMailSlots }()
		if code != "" {
			if err := sendResetMail(key, from, email, code); err != nil {
				log.Printf("Rocket Ladder : récupération e-mail : %v", err)
			}
		}
	}()
	response(w, map[string]bool{"ok": true})
}

func (a *API) confirmReset(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Code, Password string }
	if !decode(w, r, &in) {
		return
	}
	if !a.authThrottle(r) {
		problem(w, 429, "Attends avant de réessayer.")
		return
	}
	email, code := resetEmail(in.Email), strings.TrimSpace(in.Code)
	if a.Local || email == "" || len(code) != 24 || len(in.Password) < 8 || len(in.Password) > 128 {
		problem(w, 400, "Vérifie l’adresse, le code et le mot de passe (8 à 128 caractères).")
		return
	}
	digest := hashToken(code)
	valid := false
	a.Store.read(func(d Data) {
		if u := resetAccount(d, email); u != nil {
			pending := d.PasswordResets[u.ID]
			valid = pending.Until > now() && pending.Digest == digest
		}
	})
	const invalid = "Code invalide, expiré ou déjà utilisé."
	if !valid {
		problem(w, 409, invalid)
		return
	}
	saved := password(in.Password)
	if err := a.Store.change(func(d *Data) error { return completeReset(d, email, digest, saved, now()) }); err != nil {
		problem(w, 409, invalid)
		return
	}
	response(w, map[string]bool{"ok": true})
}
