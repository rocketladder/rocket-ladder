package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"strings"
	"testing"
	"time"
)

func TestFounderPermissionsAndPerks(t *testing.T) {
	staff := &User{Role: "staff"}
	owner := &User{Role: "owner"}
	admin := &User{Role: "player"}
	player := &User{}
	d := &Data{Users: map[string]*User{"admin": admin, "player": player}}
	grant := Action{Action: "founder-access", Kind: "grant", Plan: "1m", User: "player"}
	if founderAction(d, staff, grant) == nil {
		t.Fatal("Un modérateur a activé le pack.")
	}
	if err := founderAction(d, owner, Action{Action: "appointment-admin", Kind: "grant", User: "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := founderAction(d, admin, grant); err != nil {
		t.Fatal(err)
	}
	first := player.Founder.Number
	if first != 1 || !public(player).Founder {
		t.Fatal(player.Founder)
	}
	style := Action{Action: "founder-style", Avatar: "moon", Banner: "winter", Title: "pioneer"}
	if founderAction(d, player, style) == nil {
		t.Fatal("Cadre saisonnier utilisable avant récupération.")
	}
	d.Theme = "winter"
	if err := founderAction(d, player, Action{Action: "founder-event"}); err != nil {
		t.Fatal(err)
	}
	if err := founderAction(d, player, style); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"aaaa", "bbbb", "cccc"} {
		if err := founderAction(d, player, Action{Action: "founder-clip", ID: "2026-12-04_11-22-33-" + key + ".mp4"}); err != nil {
			t.Fatal(err)
		}
	}
	if founderAction(d, player, Action{Action: "founder-clip", ID: "2026-12-04_11-22-33-dddd.mp4"}) == nil {
		t.Fatal("Quatrième clip accepté.")
	}
	if err := founderAction(d, admin, Action{Action: "founder-access", Kind: "revoke", User: "player"}); err != nil {
		t.Fatal(err)
	}
	if public(player).Founder || founderAction(d, player, style) == nil {
		t.Fatal("Le compte révoqué garde des avantages.")
	}
	if err := founderAction(d, admin, grant); err != nil || player.Founder.Number != first {
		t.Fatal("Numéro perdu.", err)
	}
}

func TestFounderExpiryAndMedia(t *testing.T) {
	from := time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)
	end, ok := founderExpiry("1m", from)
	if want := time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC).Unix(); !ok || end != want {
		t.Fatalf("un mois depuis le 31 janvier : %d, attendu %d", end, want)
	}
	if end, ok := founderExpiry("lifetime", from); !ok || end != 0 {
		t.Fatal("pack à vie mal configuré")
	}
	owner := &User{Role: "owner"}
	member := &User{ID: "member", Avatar: "avatar-fixe", AvatarGIF: "avatar-animé", Banner: "bannière-fixe", BannerGIF: "bannière-animée"}
	d := &Data{Users: map[string]*User{member.ID: member}}
	grant := Action{Action: "founder-access", Kind: "grant", User: member.ID, Plan: "1m"}
	if err := founderAction(d, owner, grant); err != nil {
		t.Fatal(err)
	}
	first := member.Founder.ExpiresAt
	grant.Plan = "3m"
	if err := founderAction(d, owner, grant); err != nil || member.Founder.ExpiresAt <= first {
		t.Fatal("prolongation perdue", err)
	}
	if effectiveAvatar(member) != "avatar-animé" || effectiveBanner(member) != "bannière-animée" {
		t.Fatal("média premium absent")
	}
	member.Founder.ExpiresAt = now()
	if activeFounder(member) || founderView(member).Active || public(member).Founder || effectiveAvatar(member) != "avatar-fixe" || effectiveBanner(member) != "bannière-fixe" {
		t.Fatal("avantage exposé après expiration")
	}
	if founderAction(d, member, Action{Action: "founder-style", Title: "pioneer"}) == nil {
		t.Fatal("avantage utilisé après expiration")
	}
	grant.Plan = "lifetime"
	if err := founderAction(d, owner, grant); err != nil || !activeFounder(member) || member.Founder.ExpiresAt != 0 {
		t.Fatal("activation à vie", err)
	}
	if err := founderAction(d, owner, Action{Action: "founder-access", Kind: "revoke", User: member.ID}); err != nil || activeFounder(member) || effectiveAvatar(member) != "avatar-fixe" {
		t.Fatal("révocation à vie", err)
	}
}

func TestProfileGIFValidation(t *testing.T) {
	var b bytes.Buffer
	image := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	if err := gif.Encode(&b, image, nil); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	item := gifPrefix + base64.StdEncoding.EncodeToString(raw)
	if !validProfileGIF(item, "avatar") {
		t.Fatal("GIF valide rejeté")
	}
	if validProfileGIF(gifPrefix+base64.StdEncoding.EncodeToString(raw[:len(raw)-1]), "banner") {
		t.Fatal("GIF tronqué accepté")
	}
	if validProfileGIF(gifPrefix+strings.Repeat("A", 500000), "avatar") {
		t.Fatal("GIF trop gros accepté")
	}
}
