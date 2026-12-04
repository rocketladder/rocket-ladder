package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type GamePlayer struct {
	Name, PrimaryID                              string
	TeamNum, Goals, Shots, Saves, Assists, Score int
}
type Packet struct {
	Event string
	Data  struct {
		MatchGuid     string
		PlayerName    string
		PrimaryID     string
		WinnerTeamNum *int
		Players       []GamePlayer
		Game          struct {
			Teams      []struct{ TeamNum, Score int }
			PlaylistID int
			BReplay    bool
		}
	}
}

func (p *Packet) UnmarshalJSON(raw []byte) error {
	var envelope struct {
		Event string
		Data  json.RawMessage
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	*p = Packet{Event: envelope.Event}
	if len(envelope.Data) == 0 {
		return nil
	}
	data := envelope.Data
	if data[0] == '"' {
		var encoded string
		if err := json.Unmarshal(data, &encoded); err != nil {
			return err
		}
		data = []byte(encoded)
	}
	return json.Unmarshal(data, &p.Data)
}

type GameState struct {
	Candidate Account      `json:"candidate"`
	Status    string       `json:"status"`
	Players   []GamePlayer `json:"players"`
	Own       *GamePlayer  `json:"own"`
	Score     [2]int       `json:"score"`
	Mode      string       `json:"mode"`
}

func normalizePrimary(raw string) string {
	p := strings.Split(strings.ToLower(raw), "|")
	if len(p) != 3 || p[2] != "0" {
		return ""
	}
	switch p[0] {
	case "epicgames", "egstore":
		p[0] = "epic"
	case "ps4", "ps5", "playstation":
		p[0] = "psn"
	case "xbox", "xboxone", "xboxseries":
		p[0] = "xbl"
	case "nx", "nintendo", "nintendoswitch":
		p[0] = "switch"
	}
	return p[0] + ":" + p[1]
}
func playlist(n int) string {
	if name, ok := map[int]string{10: "Duel 1v1", 11: "Double 2v2", 13: "Standard 3v3", 27: "Panier", 28: "Rumble", 29: "Dropshot", 30: "Jour de neige"}[n]; ok {
		return name
	}
	if n <= 0 {
		return "Match Rocket League"
	}
	return fmt.Sprintf("Playlist %d", n)
}
func track(ctx context.Context, address string, account func() Account, detect func(Account), publish func(GameState), submit func(Action)) {
	stage := GameState{Status: "Rocket League connecté"}
	for ctx.Err() == nil {
		dial, cancel := context.WithTimeout(ctx, 2*time.Second)
		socket, _, err := websocket.DefaultDialer.DialContext(dial, address, nil)
		cancel()
		if err != nil {
			publish(GameState{Status: "En attente du flux du jeu"})
			select {
			case <-ctx.Done():
				return
			case <-time.After(4 * time.Second):
				continue
			}
		}
		publish(stage)
		watchSocket(ctx, socket, account, detect, publish, submit)
	}
}
func watchSocket(ctx context.Context, socket *websocket.Conn, account func() Account, detect func(Account), publish func(GameState), submit func(Action)) {
	defer socket.Close()
	socket.SetReadLimit(262144)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = socket.Close()
		case <-done:
		}
	}()
	var match string
	var last GameState
	var lastLive time.Time
	var eventCandidate GamePlayer
	var multipleJoins, receivedTick bool
	for ctx.Err() == nil {
		_, raw, err := socket.ReadMessage()
		if err != nil {
			return
		}
		var e Packet
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		d := e.Data
		switch e.Event {
		case "MatchCreated":
			match = d.MatchGuid
			eventCandidate = GamePlayer{}
			multipleJoins, receivedTick = false, false
			last = GameState{}
			publish(GameState{Status: "Match annoncé"})
		case "PlayerJoined":
			key := normalizePrimary(d.PrimaryID)
			if receivedTick || key == "" || strings.HasPrefix(key, "bot:") {
				continue
			}
			if eventCandidate.PrimaryID != "" && normalizePrimary(eventCandidate.PrimaryID) != key {
				multipleJoins = true
			}
			eventCandidate = GamePlayer{Name: d.PlayerName, PrimaryID: d.PrimaryID}
			var candidate Account
			if !multipleJoins {
				candidate = soloGameAccount([]GamePlayer{eventCandidate})
			}
			publish(GameState{Status: "Événement joueur reçu", Candidate: candidate})
		case "PlayerLeft":
			if !receivedTick {
				eventCandidate = GamePlayer{}
				publish(GameState{Status: "Match annoncé"})
			}
		case "UpdateState":
			if d.Game.BReplay {
				continue
			}
			receivedTick = true
			candidate := soloGameAccount(d.Players)
			if d.MatchGuid == "" && detect != nil && candidate.ID != "" {
				detect(candidate)
			}
			match = d.MatchGuid
			a := account()
			state := GameState{Candidate: candidate, Status: "Match en cours", Mode: playlist(d.Game.PlaylistID)}
			for _, p := range d.Players {
				if p.TeamNum != 0 && p.TeamNum != 1 {
					continue
				}
				if len(state.Players) >= 20 {
					break
				}
				state.Players = append(state.Players, p)
				if a.ID != "" && normalizePrimary(p.PrimaryID) == a.Platform+":"+a.ID {
					own := p
					state.Own = &own
				}
			}
			for _, team := range d.Game.Teams {
				if team.TeamNum == 0 || team.TeamNum == 1 {
					state.Score[team.TeamNum] = team.Score
				}
			}
			last = state
			publish(state)
			if state.Own != nil && time.Since(lastLive) >= 6*time.Second {
				lastLive = time.Now()
				own := state.Own
				submit(Action{Action: "live", LiveData: LiveData{Goals: own.Goals, Saves: own.Saves, Score: own.Score, Mode: state.Mode}})
			}
		case "MatchEnded":
			if !receivedTick {
				publish(GameState{Status: "Match terminé"})
			}
			if match == "" || d.MatchGuid != match || d.WinnerTeamNum == nil || (*d.WinnerTeamNum != 0 && *d.WinnerTeamNum != 1) || last.Own == nil {
				continue
			}
			own := *last.Own
			won := own.TeamNum == *d.WinnerTeamNum
			active := account()
			if normalizePrimary(own.PrimaryID) != accountKey(active) {
				continue
			}
			submit(Action{Action: "telemetry", Performance: Performance{ID: strings.ToLower(match), Account: accountKey(active),
				Mode: last.Mode, At: now(), Won: won, Goals: own.Goals, Shots: own.Shots, Saves: own.Saves, Assists: own.Assists, Score: own.Score, FinalScore: &[2]int{last.Score[own.TeamNum], last.Score[1-own.TeamNum]}}})
			proof := GameEvidence{GUID: strings.ToLower(match), Score: last.Score, Winner: *d.WinnerTeamNum}
			for _, p := range last.Players {
				key := normalizePrimary(p.PrimaryID)
				if p.TeamNum == 0 {
					proof.Blue = append(proof.Blue, key)
				} else if p.TeamNum == 1 {
					proof.Orange = append(proof.Orange, key)
				}
			}
			submit(Action{Action: "game-evidence", Evidence: proof})
			publish(GameState{Status: "Match terminé", Players: last.Players, Own: last.Own, Score: last.Score, Mode: last.Mode})
		case "MatchDestroyed":
			if d.MatchGuid == match {
				match = ""
				eventCandidate = GamePlayer{}
				multipleJoins, receivedTick = false, false
				last = GameState{}
				publish(GameState{Status: "Rocket League connecté"})
			}
		}
	}
}
