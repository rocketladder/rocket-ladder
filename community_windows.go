//go:build windows && !server

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const communityAsset = "Rocket-Ladder-Serveur.json"

func fetchCommunity() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return "", errors.New("Impossible de joindre GitHub. Réessaie dans un instant.")
	}
	defer resp.Body.Close()
	var release struct {
		Tag    string        `json:"tag_name"`
		Assets []updateAsset `json:"assets"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release) != nil {
		return "", errors.New("Impossible de lire la dernière release Rocket Ladder.")
	}
	for _, asset := range release.Assets {
		if asset.Name != communityAsset {
			continue
		}
		link, err := url.Parse(asset.DownloadURL)
		if err != nil || link.Scheme != "https" || link.Host != "github.com" || link.User != nil ||
			!strings.HasSuffix(link.Path, "/releases/download/"+release.Tag+"/"+communityAsset) ||
			asset.Size <= 0 || asset.Size > 4096 {
			return "", errors.New("Configuration communautaire invalide.")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
		if err != nil {
			return "", err
		}
		file, err := updateHTTP.Do(req)
		if err != nil {
			return "", errors.New("Impossible de récupérer l’adresse du serveur Rocket Ladder.")
		}
		defer file.Body.Close()
		data, err := io.ReadAll(io.LimitReader(file.Body, asset.Size+1))
		sum := sha256.Sum256(data)
		if err != nil || file.StatusCode != http.StatusOK || int64(len(data)) != asset.Size ||
			!strings.EqualFold(asset.Digest, "sha256:"+hex.EncodeToString(sum[:])) {
			return "", errors.New("La configuration communautaire n’a pas passé la vérification d’intégrité.")
		}
		var config struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(data, &config); err != nil {
			return "", errors.New("Configuration communautaire illisible.")
		}
		return communityOrigin(config.URL)
	}
	return "", errors.New("Le serveur communautaire n’est pas encore annoncé dans la release GitHub.")
}

func (d *Desktop) findCommunity() bool {
	d.mu.Lock()
	if d.communityLoading || d.community != "" {
		d.mu.Unlock()
		return false
	}
	d.communityLoading = true
	d.communityError = ""
	d.mu.Unlock()
	go func() {
		address, err := fetchCommunity()
		d.mu.Lock()
		defer d.mu.Unlock()
		d.communityLoading = false
		d.community = address
		if err != nil {
			d.communityError = err.Error()
		}
	}()
	return true
}
