package main

import "strings"

func soloGameAccount(players []GamePlayer) Account {
	var detected Account
	for _, player := range players {
		if player.TeamNum != 0 && player.TeamNum != 1 {
			continue
		}
		rawPlatform, _, _ := strings.Cut(strings.ToLower(player.PrimaryID), "|")
		if rawPlatform == "bot" {
			continue
		}
		if detected.ID != "" {
			return Account{}
		}
		platform, uid, ok := strings.Cut(normalizePrimary(player.PrimaryID), ":")
		name := trim(player.Name, 48)
		if !ok || (platform != "epic" && platform != "steam") || !accountPattern.MatchString(uid) || name == "" {
			return Account{}
		}
		detected = Account{Platform: platform, ID: uid, Handle: name}
	}
	return detected
}

func statsINI(raw string) string {
	ending := "\n"
	if strings.Contains(raw, "\r\n") {
		ending = "\r\n"
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(normalized, "\n"), "\n")
	dest := make([]string, 0, len(lines)+4)
	inside, found := false, false
	for _, line := range lines {
		clean := strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if strings.HasPrefix(clean, "[") && strings.HasSuffix(clean, "]") {
			inside = strings.EqualFold(clean, "[TAGame.MatchStatsExporter_TA]")
			if inside {
				dest = append(dest, line)
				if !found {
					dest = append(dest, "PacketSendRate=2", "WebPort=49124")
					found = true
				}
				continue
			}
		}
		if inside {
			key, _, ok := strings.Cut(clean, "=")
			if ok {
				switch strings.ToLower(strings.TrimSpace(key)) {
				case "packetsendrate", "webport":
					continue
				}
			}
		}
		dest = append(dest, line)
	}
	if !found {
		if len(dest) > 0 && dest[len(dest)-1] != "" {
			dest = append(dest, "")
		}
		dest = append(dest, "[TAGame.MatchStatsExporter_TA]", "PacketSendRate=2", "WebPort=49124")
	}
	return strings.Join(dest, ending) + ending
}
