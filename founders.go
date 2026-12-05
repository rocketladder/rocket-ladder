package main

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type FounderPack struct {
	Plan      string          `json:"plan,omitempty"`
	ExpiresAt int64           `json:"expires_at,omitempty"`
	Page      string          `json:"page,omitempty"`
	Events    map[string]bool `json:"events,omitempty"`
	Number    int             `json:"number"`
	Since     int64           `json:"since"`
	Active    bool            `json:"active"`
	Avatar    string          `json:"avatar,omitempty"`
	Banner    string          `json:"banner,omitempty"`
	Intro     string          `json:"intro,omitempty"`
	Title     string          `json:"title,omitempty"`
	Clips     []string        `json:"clips,omitempty"`
}

func canManagePack(role string) bool { return role == "admin" || role == "owner" }

func paypalLink(variable string) string {
	raw := strings.TrimSpace(os.Getenv(variable))
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Path == "" || u.Path == "/" {
		return ""
	}
	switch u.Host {
	case "www.paypal.com", "paypal.com", "paypal.me", "www.paypal.me":
		return raw
	}
	return ""
}

func seasonStart() int64 {
	date, err := time.Parse("2006-01-02", os.Getenv("RL_SEASON_START"))
	if err != nil || date.Unix() > now() {
		return 0
	}
	return date.Unix()
}

var founderClipName = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}-[A-Za-z0-9_-]{4}\.mp4$`)

func activeFounder(u *User) bool {
	return u != nil && u.Founder.Active && (u.Founder.ExpiresAt == 0 || u.Founder.ExpiresAt > now())
}

func founderView(u *User) FounderPack {
	if activeFounder(u) {
		return u.Founder
	}
	return FounderPack{Number: u.Founder.Number, Since: u.Founder.Since, Plan: u.Founder.Plan, ExpiresAt: u.Founder.ExpiresAt}
}

func founderExpiry(plan string, from time.Time) (int64, bool) {
	months := map[string]int{"1m": 1, "3m": 3, "1y": 12}[plan]
	if months == 0 {
		return 0, plan == "lifetime"
	}
	first := time.Date(from.Year(), from.Month()+time.Month(months), 1, from.Hour(), from.Minute(), from.Second(), 0, time.UTC)
	lastDay := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(from.Day(), lastDay)-1).Unix(), true
}

func founderAction(d *Data, u *User, in Action) error {
	switch in.Action {
	case "founder-access":
		if !canManagePack(u.Role) {
			return errors.New("Action réservée à l’Administration.")
		}
		target := d.Users[in.User]
		if target == nil {
			return errors.New("Ce profil est introuvable.")
		}
		switch in.Kind {
		case "grant", "set":
			from := time.Now().UTC()
			if in.Kind == "grant" && activeFounder(target) {
				if target.Founder.Plan == "lifetime" && in.Plan != "lifetime" {
					return errors.New("Retire d’abord le pack à vie pour changer sa durée.")
				}
				if target.Founder.ExpiresAt > from.Unix() {
					from = time.Unix(target.Founder.ExpiresAt, 0).UTC()
				}
			}
			expires, ok := founderExpiry(in.Plan, from)
			if !ok {
				return errors.New("Choisis un pack de 1 mois, 3 mois, 1 an ou à vie.")
			}
			if target.Founder.Number == 0 {
				for _, player := range d.Users {
					d.FounderSequence = max(d.FounderSequence, player.Founder.Number)
				}
				d.FounderSequence++
				target.Founder = FounderPack{Number: d.FounderSequence, Since: now(), Title: "pioneer"}
			}
			target.Founder.Active, target.Founder.Plan, target.Founder.ExpiresAt = true, in.Plan, expires
		case "revoke":
			target.Founder.Active = false
		default:
			return errors.New("Accès invalide.")
		}
	case "appointment-admin":
		if u.Role != "owner" {
			return errors.New("Seul le fondateur peut nommer un administrateur.")
		}
		target := d.Users[in.User]
		if target == nil || target.Role == "owner" {
			return errors.New("Ce rôle ne peut pas être modifié.")
		}
		switch in.Kind {
		case "grant":
			target.Role = "admin"
		case "revoke":
			if target.Role != "admin" {
				return errors.New("Ce compte n’est pas administrateur.")
			}
			target.Role = "staff"
		default:
			return errors.New("Rôle invalide.")
		}
	case "founder-clip":
		if !activeFounder(u) {
			return errors.New("Ce profil n’a pas le Pack Fondateur.")
		}
		if !founderClipName.MatchString(in.ID) {
			return errors.New("Nom de clip invalide.")
		}
		for i, clip := range u.Founder.Clips {
			if clip == in.ID {
				u.Founder.Clips = append(u.Founder.Clips[:i], u.Founder.Clips[i+1:]...)
				return nil
			}
		}
		if len(u.Founder.Clips) >= 3 {
			return errors.New("La vitrine contient déjà trois clips.")
		}
		u.Founder.Clips = append(u.Founder.Clips, in.ID)
	case "founder-event":
		if !activeFounder(u) {
			return errors.New("Ce profil n’a pas le Pack Fondateur.")
		}
		switch d.Theme {
		case "winter", "halloween", "spring":
			if u.Founder.Events == nil {
				u.Founder.Events = make(map[string]bool)
			}
			u.Founder.Events[d.Theme] = true
		default:
			return errors.New("Aucun cosmétique événementiel disponible actuellement.")
		}
	case "founder-style":
		if !activeFounder(u) {
			return errors.New("Ce profil n’a pas le Pack Fondateur.")
		}
		switch in.Title {
		case "", "pioneer":
		default:
			return errors.New("Titre du pack invalide.")
		}
		for _, style := range []string{in.Avatar, in.Banner, in.Kind, in.Text} {
			switch style {
			case "", "moon", "cyan", "chrome", "gold":
			case "winter", "halloween", "spring":
				if !u.Founder.Events[style] {
					return errors.New("Récupère d’abord ce cadre pendant son événement.")
				}
			default:
				return errors.New("Style inconnu.")
			}
		}
		u.Founder.Avatar, u.Founder.Banner, u.Founder.Intro, u.Founder.Title, u.Founder.Page = in.Avatar, in.Banner, in.Kind, in.Title, in.Text
	}
	return nil
}
