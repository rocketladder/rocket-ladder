package main

import (
	"errors"
	"net/http"
	"sort"
)

type SupportMessage struct {
	Name  string `json:"name"`
	Staff bool   `json:"staff"`
	Text  string `json:"text"`
	At    int64  `json:"at"`
}

type SupportTicket struct {
	ID           string           `json:"id"`
	User         string           `json:"user"`
	Name         string           `json:"name"`
	Subject      string           `json:"subject"`
	Category     string           `json:"category"`
	Assigned     string           `json:"assigned,omitempty"`
	AssignedName string           `json:"assigned_name,omitempty"`
	Closed       bool             `json:"closed"`
	Updated      int64            `json:"updated"`
	Messages     []SupportMessage `json:"messages,omitempty"`
}

func (a *API) support(w http.ResponseWriter, r *http.Request) {
	id := a.auth(r)
	if id == "" {
		problem(w, 401, "Session expirée.")
		return
	}
	selected := r.URL.Query().Get("id")
	tickets := []SupportTicket{}
	var thread *SupportTicket
	a.Store.read(func(d Data) {
		viewer := d.Users[id]
		if viewer == nil || banned(viewer) {
			return
		}
		for _, ticket := range d.Tickets {
			if ticket.User != id && !canSupport(viewer.Role) {
				continue
			}
			row := *ticket
			if selected == ticket.ID {
				thread = &row
				continue
			}
			row.Messages = nil
			tickets = append(tickets, row)
		}
	})
	if selected != "" {
		if thread == nil {
			problem(w, 404, "Demande introuvable.")
			return
		}
		response(w, thread)
		return
	}
	sort.Slice(tickets, func(i, j int) bool {
		if tickets[i].Closed != tickets[j].Closed {
			return !tickets[i].Closed
		}
		if tickets[i].Updated == tickets[j].Updated {
			return tickets[i].ID < tickets[j].ID
		}
		return tickets[i].Updated > tickets[j].Updated
	})
	response(w, tickets)
}

func supportAction(d *Data, u *User, in Action) error {
	text := trim(in.Text, 1500)
	if in.Action == "support-open" {
		subject := trim(in.Name, 80)
		switch in.Kind {
		case "account", "technical", "moderation", "other":
		default:
			return errors.New("Choisis une catégorie.")
		}
		if subject == "" || text == "" {
			return errors.New("Ajoute un sujet et un message.")
		}
		open, total := 0, 0
		for _, ticket := range d.Tickets {
			if ticket.User == u.ID {
				total++
				if !ticket.Closed {
					open++
				}
			}
		}
		if open >= 3 || total >= 100 {
			return errors.New("Tu as atteint la limite de demandes. Réponds dans un ticket existant.")
		}
		if d.Tickets == nil {
			d.Tickets = make(map[string]*SupportTicket)
		}
		id := secret(9)
		d.Tickets[id] = &SupportTicket{ID: id, User: u.ID, Name: u.Name, Subject: subject, Category: in.Kind, Updated: now(),
			Messages: []SupportMessage{{Name: u.Name, Text: text, At: now()}}}
		return nil
	}
	ticket := d.Tickets[in.ID]
	if ticket == nil || (ticket.User != u.ID && !canSupport(u.Role)) {
		return errors.New("Demande introuvable.")
	}
	switch in.Action {
	case "support-reply":
		if ticket.Closed || text == "" {
			return errors.New("La demande est fermée ou le message est vide.")
		}
		if len(ticket.Messages) >= 100 {
			return errors.New("Cette demande a atteint sa limite de messages.")
		}
		ticket.Messages = append(ticket.Messages, SupportMessage{Name: u.Name, Staff: ticket.User != u.ID, Text: text, At: now()})
	case "support-claim":
		if !canSupport(u.Role) || ticket.Closed {
			return errors.New("La prise en charge est indisponible.")
		}
		if ticket.Assigned != "" && ticket.Assigned != u.ID && u.Role != "owner" && u.Role != "admin" {
			return errors.New("Cette demande est déjà prise en charge.")
		}
		ticket.Assigned, ticket.AssignedName = u.ID, u.Name
	case "support-close":
		if !canSupport(u.Role) {
			return errors.New("Seule l’équipe peut fermer la demande.")
		}
		ticket.Closed = true
	case "support-delete":
		if !canSupport(u.Role) || !ticket.Closed {
			return errors.New("Seule l’équipe peut supprimer une demande fermée.")
		}
		delete(d.Tickets, ticket.ID)
		return nil
	case "support-reopen":
		if !canSupport(u.Role) {
			return errors.New("Seule l’équipe peut rouvrir la demande.")
		}
		ticket.Closed = false
	}
	ticket.Updated = now()
	return nil
}
