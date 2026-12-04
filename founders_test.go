package main

import "testing"

func TestFounderPermissionsAndPerks(t *testing.T) {
	staff := &User{Role: "staff"}
	owner := &User{Role: "owner"}
	admin := &User{Role: "player"}
	player := &User{}
	d := &Data{Users: map[string]*User{"admin": admin, "player": player}}
	grant := Action{Action: "founder-access", Kind: "grant", User: "player"}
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
