package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Mode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int    `json:"size"`
}

var modes = []Mode{{"1v1", "Duel 1v1", 1}, {"2v2", "Double 2v2", 2}, {"3v3", "Standard 3v3", 3}, {"rumble", "Rumble", 3}, {"dropshot", "Dropshot", 3}, {"snow", "Jour de neige", 3}, {"hoops", "Panier", 2}}

func modeOf(id string) (Mode, bool) {
	for _, m := range modes {
		if m.ID == id {
			return m, true
		}
	}
	return Mode{}, false
}

type Account struct {
	Platform string `json:"platform"`
	ID       string `json:"id"`
	Handle   string `json:"handle"`
}
type Performance struct {
	FinalScore *[2]int `json:"final_score,omitempty"`
	ID         string  `json:"id"`
	Account    string  `json:"account,omitempty"`
	Mode       string  `json:"mode"`
	At         int64   `json:"at"`
	Won        bool    `json:"won"`
	Goals      int     `json:"goals"`
	Shots      int     `json:"shots"`
	Saves      int     `json:"saves"`
	Assists    int     `json:"assists"`
	Score      int     `json:"score"`
}
type Rating struct {
	Elo    int `json:"elo"`
	Played int `json:"played"`
	Wins   int `json:"wins"`
}
type Point struct {
	At   int64  `json:"at"`
	Mode string `json:"mode"`
	Elo  int    `json:"elo"`
}
type User struct {
	BanUntil         int64                      `json:"ban_until,omitempty"`
	BanReason        string                     `json:"ban_reason,omitempty"`
	MuteUntil        int64                      `json:"mute_until,omitempty"`
	StaffNotices     []StaffNotice              `json:"staff_notices,omitempty"`
	ShareGame        bool                       `json:"share_game,omitempty"`
	StaffBadge       string                     `json:"staff_badge,omitempty"`
	Founder          FounderPack                `json:"founder"`
	ID               string                     `json:"id"`
	Name             string                     `json:"name"`
	Title            string                     `json:"title,omitempty"`
	CustomTitle      string                     `json:"custom_title,omitempty"`
	Email            string                     `json:"email"`
	Password         string                     `json:"password"`
	Role             string                     `json:"role"`
	Accounts         []Account                  `json:"accounts"`
	Avatar           string                     `json:"avatar,omitempty"`
	Banner           string                     `json:"banner,omitempty"`
	AvatarGIF        string                     `json:"avatar_gif,omitempty"`
	BannerGIF        string                     `json:"banner_gif,omitempty"`
	Game             Account                    `json:"game"`
	Live             bool                       `json:"live"`
	Ratings          map[string]Rating          `json:"ratings"`
	ArchivedAccounts map[string]ArchivedAccount `json:"archived_accounts,omitempty"`
	Performances     []Performance              `json:"performances"`
	Progress         []Point                    `json:"progress"`
}
type Session struct {
	User  string
	Until int64
}
type QueueEntry struct {
	User string
	At   int64
}
type Match struct {
	ID           string                  `json:"id"`
	Mode         string                  `json:"mode"`
	Blue         []string                `json:"blue"`
	Orange       []string                `json:"orange"`
	Lobby        string                  `json:"lobby"`
	Password     string                  `json:"password"`
	Created      int64                   `json:"created"`
	Status       string                  `json:"status"`
	Reports      map[string][2]int       `json:"reports"`
	Accounts     map[string]string       `json:"accounts,omitempty"`
	Evidence     map[string]GameEvidence `json:"evidence,omitempty"`
	EvidenceGUID string                  `json:"evidence_guid,omitempty"`
	Source       string                  `json:"source,omitempty"`
	Result       [2]int                  `json:"result"`
}
type Message struct {
	ID     string `json:"id"`
	User   string `json:"user"`
	Author string `json:"author"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Reply  string `json:"reply,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Elo    int    `json:"elo,omitempty"`
	At     int64  `json:"at"`
}
type LiveData struct {
	User  string `json:"user"`
	At    int64  `json:"at"`
	Goals int    `json:"goals"`
	Saves int    `json:"saves"`
	Score int    `json:"score"`
	Mode  string `json:"mode"`
}
type Data struct {
	Tickets         map[string]*SupportTicket
	PasswordResets  map[string]PasswordReset
	Friends         map[string]Friendship
	Direct          map[string][]DirectMessage
	FounderSequence int
	Theme           string
	Users           map[string]*User
	Sessions        map[string]Session
	Subjects        map[string]string
	Queues          map[string][]QueueEntry
	Matches         map[string]*Match
	Messages        []Message
	Live            map[string]LiveData
}
type Store struct {
	mu   sync.Mutex
	path string
	d    Data
}

func openStore(path string) (*Store, error) {
	s := &Store{path: path, d: Data{Users: map[string]*User{}, Sessions: map[string]Session{}, Subjects: map[string]string{}, Queues: map[string][]QueueEntry{}, Matches: map[string]*Match{}, Live: map[string]LiveData{}}}
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &s.d)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	for key, messages := range s.d.Direct {
		edge := s.d.Friends[key]
		var previous int64
		for i := range messages {
			if messages[i].ID <= previous {
				messages[i].ID = previous + 1
				edge.ReadFrom = max(edge.ReadFrom, messages[i].ID)
				edge.ReadTo = max(edge.ReadTo, messages[i].ID)
			}
			previous = messages[i].ID
		}
		if edge.Kind == "accepted" {
			s.d.Friends[key] = edge
		}
	}
	for _, u := range s.d.Users {
		if len(u.Accounts) == 0 && u.Game.ID != "" {
			u.Accounts = []Account{u.Game}
		}
		u.archiveLegacyAccounts()
	}
	return s, nil
}
func (s *Store) read(fn func(Data)) { s.mu.Lock(); defer s.mu.Unlock(); fn(s.d) }
func (s *Store) change(fn func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	var next Data
	if err = json.Unmarshal(b, &next); err != nil {
		return err
	}
	if err = fn(&next); err != nil {
		return err
	}
	out, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), "ladder-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(out)
	if err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(temp.Name(), s.path); err != nil {
		return err
	}
	s.d = next
	return nil
}
func secret(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func hashToken(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func now() int64                { return time.Now().Unix() }
func rating(u *User, mode string) Rating {
	r, ok := u.Ratings[mode]
	if !ok {
		r.Elo = 1000
	}
	return r
}
func contains(xs []string, id string) bool {
	for _, v := range xs {
		if v == id {
			return true
		}
	}
	return false
}
func activeMatch(d Data, id string) *Match {
	for _, m := range d.Matches {
		if (m.Status == "open" || m.Status == "disputed") && (contains(m.Blue, id) || contains(m.Orange, id)) {
			return m
		}
	}
	return nil
}
func trim(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}
