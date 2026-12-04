package main

import "testing"

func TestPasswordRecovery(t *testing.T) {
	u := &User{ID: "one", Email: "nocta@example.org", Password: "old"}
	d := &Data{Users: map[string]*User{"one": u}, Sessions: map[string]Session{"old-session": {User: "one"}, "other-session": {User: "two"}}}
	if code, _ := prepareReset(d, "missing@example.org", 1000); code != "" {
		t.Fatal("Code attribué à un compte absent")
	}
	code, err := prepareReset(d, u.Email, 1000)
	if err != nil || len(code) != 24 || d.PasswordResets[u.ID].Digest == code {
		t.Fatal("Code absent ou stocké en clair", err)
	}
	if repeated, _ := prepareReset(d, u.Email, 1001); repeated != "" {
		t.Fatal("La temporisation a été ignorée")
	}
	if err := completeReset(d, u.Email, hashToken(code), "new", 1900); err == nil {
		t.Fatal("Code expiré accepté")
	}
	if err := completeReset(d, u.Email, hashToken("bad"), "new", 1010); err == nil {
		t.Fatal("Code incorrect accepté")
	}
	if err := completeReset(d, u.Email, hashToken(code), "new", 1010); err != nil {
		t.Fatal(err)
	}
	if u.Password != "new" || len(d.Sessions) != 1 || d.Sessions["other-session"].User != "two" {
		t.Fatal("Mot de passe ou sessions incorrects")
	}
	if err := completeReset(d, u.Email, hashToken(code), "another", 1011); err == nil {
		t.Fatal("Code réutilisé")
	}
}
