package main

import (
	"cmp"
	"slices"
	"strings"
)

const accountMatchLimit = 500

type ArchivedAccount struct {
	Account Account       `json:"account"`
	Matches []Performance `json:"matches,omitempty"`
}

type accountHistoryCard struct {
	Account Account `json:"account"`
	Played  int     `json:"played"`
}

func (u *User) archiveAccount(account Account) {
	key := accountKey(account)
	if u.ArchivedAccounts == nil {
		u.ArchivedAccounts = make(map[string]ArchivedAccount)
	}
	entry := u.ArchivedAccounts[key]
	entry.Account = account
	kept := u.Performances[:0]
	for _, match := range u.Performances {
		if match.Account == key {
			entry.Matches = append(entry.Matches, match)
		} else {
			kept = append(kept, match)
		}
	}
	clear(u.Performances[len(kept):])
	u.Performances = kept
	u.ArchivedAccounts[key] = entry
}

func (u *User) restoreAccountHistory(key string) {
	entry, ok := u.ArchivedAccounts[key]
	if !ok {
		return
	}
	u.Performances = append(u.Performances, entry.Matches...)
	slices.SortStableFunc(u.Performances, func(a, b Performance) int { return cmp.Compare(a.At, b.At) })
	delete(u.ArchivedAccounts, key)
}

func (u *User) archiveLegacyAccounts() {
	linked := make(map[string]bool, len(u.Accounts))
	for _, account := range u.Accounts {
		linked[accountKey(account)] = true
	}
	detached := map[string]Account{}
	for _, match := range u.Performances {
		if linked[match.Account] {
			continue
		}
		platform, id, ok := strings.Cut(match.Account, ":")
		if !ok || !validPlatform(platform) || !accountPattern.MatchString(id) {
			continue
		}
		detached[match.Account] = Account{Platform: platform, ID: id, Handle: id}
	}
	for key, account := range detached {
		if entry, ok := u.ArchivedAccounts[key]; ok {
			account = entry.Account
		}
		u.archiveAccount(account)
	}
}

func (u *User) archivedAccountCards() []accountHistoryCard {
	cards := make([]accountHistoryCard, 0, len(u.ArchivedAccounts))
	for _, entry := range u.ArchivedAccounts {
		cards = append(cards, accountHistoryCard{Account: entry.Account, Played: len(entry.Matches)})
	}
	slices.SortFunc(cards, func(a, b accountHistoryCard) int {
		return cmp.Compare(accountKey(a.Account), accountKey(b.Account))
	})
	return cards
}

func (u *User) recordPerformance(p Performance) {
	u.Performances = append(u.Performances, p)
	count := 0
	for i := len(u.Performances) - 1; i >= 0; i-- {
		if u.Performances[i].Account != p.Account {
			continue
		}
		count++
		if count > accountMatchLimit {
			u.Performances = slices.Delete(u.Performances, i, i+1)
		}
	}
}
