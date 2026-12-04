package main

import (
	"errors"
	"fmt"
)

type StaffNotice struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	At     int64  `json:"at"`
	By     string `json:"by"`
}

func roleRank(role string) int {
	switch role {
	case "owner":
		return 4
	case "admin":
		return 3
	case "staff":
		return 2
	case "support":
		return 1
	default:
		return 0
	}
}

func mayManage(actor, target *User) bool {
	return actor != nil && target != nil && actor.ID != target.ID && roleRank(actor.Role) > roleRank(target.Role)
}

func canSupport(role string) bool { return roleRank(role) > 0 }

func banned(u *User) bool { return u != nil && (u.BanUntil == -1 || u.BanUntil > now()) }

func staffSanction(d *Data, actor *User, in Action) error {
	target := d.Users[in.User]
	if !canModerate(actor.Role) || !mayManage(actor, target) {
		return errors.New("Tu ne peux pas sanctionner ce compte.")
	}
	reason := trim(in.Text, 300)
	if reason == "" {
		return errors.New("Indique un motif.")
	}
	at := now()
	if in.Minutes < 0 || in.Minutes > 525600 {
		return errors.New("Durée invalide (maximum un an).")
	}
	switch in.Kind {
	case "mute":
		if in.Minutes == 0 {
			return errors.New("Choisis une durée pour la mise en sourdine.")
		}
		target.MuteUntil = at + int64(in.Minutes)*60
	case "unmute":
		target.MuteUntil = 0
	case "ban":
		target.BanUntil = -1
		if in.Minutes > 0 {
			target.BanUntil = at + int64(in.Minutes)*60
		}
		target.BanReason = reason
		removeQueue(d, target.ID)
		delete(d.Live, target.ID)
		for key, session := range d.Sessions {
			if session.User == target.ID {
				delete(d.Sessions, key)
			}
		}
	case "unban":
		target.BanUntil = 0
		target.BanReason = ""
	case "warning":
	default:
		return errors.New("Sanction inconnue.")
	}
	target.StaffNotices = append(target.StaffNotices, StaffNotice{Kind: in.Kind, Reason: reason, At: at, By: actor.ID})
	if len(target.StaffNotices) > 40 {
		target.StaffNotices = target.StaffNotices[len(target.StaffNotices)-40:]
	}
	return nil
}

func muteError(u *User) error {
	if u.MuteUntil > now() {
		return fmt.Errorf("Ton compte est muet. Temps restant : %d min.", (u.MuteUntil-now()+59)/60)
	}
	return nil
}

func staffEditProfile(d *Data, actor *User, in Action) error {
	target := d.Users[in.User]
	if !canManagePack(actor.Role) || !mayManage(actor, target) {
		return errors.New("Tu ne peux pas gérer ce profil.")
	}
	switch in.Kind {
	case "rename":
		name := trim(in.Name, 24)
		if len([]rune(name)) < 2 {
			return errors.New("Choisis un pseudo de 2 à 24 caractères.")
		}
		target.Name = name
	case "clear-avatar":
		target.Avatar, target.AvatarGIF = "", ""
	case "clear-banner":
		target.Banner, target.BannerGIF = "", ""
	default:
		return errors.New("Modification de profil inconnue.")
	}
	return nil
}
