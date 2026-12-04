package main

import "net/http"

type InboxItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Unread int    `json:"unread,omitempty"`
	Last   int64  `json:"last,omitempty"`
	At     int64  `json:"at,omitempty"`
}

func (a *API) inbox(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	requests, threads := []InboxItem{}, []InboxItem{}
	a.Store.read(func(d Data) {
		for key, edge := range d.Friends {
			other := d.Users[friendOf(edge, id)]
			if other == nil {
				continue
			}
			item := InboxItem{ID: other.ID, Name: other.Name}
			if edge.Kind == "pending" && edge.To == id {
				requests = append(requests, item)
			}
			if edge.Kind != "accepted" {
				continue
			}
			seen := edge.ReadTo
			if edge.From == id {
				seen = edge.ReadFrom
			}
			for _, msg := range d.Direct[key] {
				if msg.From == other.ID && msg.ID > seen {
					item.Unread++
					item.Last, item.At = msg.ID, msg.At
				}
			}
			if item.Unread > 0 {
				threads = append(threads, item)
			}
		}
	})
	response(w, map[string][]InboxItem{"requests": requests, "threads": threads})
}

func (a *API) typing(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	var in struct {
		Peer   string
		Active bool
	}
	if !decode(w, r, &in) {
		return
	}
	allowed := false
	a.Store.read(func(d Data) {
		if d.Users[in.Peer] == nil || d.Users[id] == nil || d.Users[id].MuteUntil > now() || in.Peer == id || d.Friends[friendPair(id, in.Peer)].Kind != "accepted" {
			return
		}
		allowed = true
		a.presenceMu.Lock()
		defer a.presenceMu.Unlock()
		if a.presence == nil {
			a.presence = make(map[string]MemberPresence)
		}
		p := a.presence[id]
		if in.Active {
			p.At = now()
			p.TypingTo, p.TypingUntil = in.Peer, p.At+6
		} else if p.TypingTo == in.Peer {
			p.TypingTo, p.TypingUntil = "", 0
		}
		a.presence[id] = p
	})
	if !allowed {
		problem(w, 403, "Cette conversation est réservée aux amis.")
		return
	}
	response(w, map[string]bool{"ok": true})
}
