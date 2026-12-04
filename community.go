package main

import (
	"errors"
	"net/url"
	"strings"
)

func communityOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("La configuration doit indiquer l’origine HTTPS du serveur Rocket Ladder.")
	}
	return u.Scheme + "://" + u.Host, nil
}
