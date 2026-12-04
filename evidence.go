package main

import (
	"errors"
	"regexp"
	"strings"
)

type GameEvidence struct {
	GUID   string   `json:"guid"`
	Blue   []string `json:"blue"`
	Orange []string `json:"orange"`
	Score  [2]int   `json:"score"`
	Winner int      `json:"winner"`
}

var gameGUID = regexp.MustCompile(`^[a-zA-Z0-9-]{12,80}$`)

func accountKey(a Account) string {
	if a.ID == "" {
		return ""
	}
	return a.Platform + ":" + a.ID
}
func matchingRoster(expected, observed []string) bool {
	if len(expected) != len(observed) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range observed {
		if id == "" || seen[id] || !contains(expected, id) {
			return false
		}
		seen[id] = true
	}
	return true
}
func observeRanked(d *Data, user, matchID string, proof GameEvidence) error {
	m := activeMatch(*d, user)
	if m == nil || m.ID != matchID || m.Status != "open" {
		return errors.New("Match de ligue actif introuvable.")
	}
	if !gameGUID.MatchString(proof.GUID) || proof.Score[0] < 0 || proof.Score[1] < 0 ||
		proof.Score[0] > 99 || proof.Score[1] > 99 || proof.Score[0] == proof.Score[1] {
		return errors.New("Score de jeu incomplet.")
	}
	winner := 0
	if proof.Score[1] > proof.Score[0] {
		winner = 1
	}
	if winner != proof.Winner {
		return errors.New("Le vainqueur et le score de jeu divergent.")
	}
	expected := func(ids []string) []string {
		keys := make([]string, 0, len(ids))
		for _, id := range ids {
			keys = append(keys, m.Accounts[id])
		}
		return keys
	}
	blue, orange := expected(m.Blue), expected(m.Orange)
	if !matchingRoster(blue, proof.Blue) || !matchingRoster(orange, proof.Orange) {
		return errors.New("Les comptes présents dans le jeu ne correspondent pas aux équipes.")
	}
	proof.GUID = strings.ToLower(proof.GUID)
	for _, other := range d.Matches {
		if other.ID != m.ID && other.EvidenceGUID == proof.GUID {
			return errors.New("Cette partie a déjà crédité la ligue.")
		}
	}
	if m.Evidence == nil {
		m.Evidence = map[string]GameEvidence{}
	}
	m.Evidence[user] = proof
	seenBlue, seenOrange := false, false
	for uid, v := range m.Evidence {
		if v.Score != proof.Score || v.GUID != proof.GUID || v.Winner != proof.Winner {
			m.Status = "disputed"
			return nil
		}
		seenBlue = seenBlue || contains(m.Blue, uid)
		seenOrange = seenOrange || contains(m.Orange, uid)
	}
	for _, score := range m.Reports {
		if score != proof.Score {
			m.Status = "disputed"
			return nil
		}
	}
	if seenBlue && seenOrange {
		m.EvidenceGUID = proof.GUID
		m.Source = "Données des deux équipes"
		rateMatch(d, m, proof.Score)
	}
	return nil
}
