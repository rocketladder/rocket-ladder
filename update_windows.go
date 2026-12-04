//go:build windows && !server

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const releasesURL = "https://api.github.com/repositories/1483636245/releases/latest"
const releaseAsset = "Rocket-Ladder-Studio.exe"
const maxUpdateSize int64 = 128 << 20

type updateAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Digest      string `json:"digest"`
	Size        int64  `json:"size"`
}

type appUpdater struct {
	mu               sync.Mutex
	asset            updateAsset
	version, message string
	working          bool
}

var updateHTTP = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) < 6 && req.URL.Scheme == "https" {
		switch req.URL.Host {
		case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		}
	}
	return errors.New("Redirection de mise à jour inattendue.")
}}

func (u *appUpdater) check() (bool, error) {
	u.mu.Lock()
	if u.working {
		u.mu.Unlock()
		return false, nil
	}
	u.working = true
	u.mu.Unlock()
	go func() {
		tag, asset, err := latestUpdate()
		u.mu.Lock()
		defer u.mu.Unlock()
		u.working = false
		u.version, u.asset, u.message = tag, asset, ""
		if err != nil {
			u.message = err.Error()
		}
	}()
	return true, nil
}

func latestUpdate() (string, updateAsset, error) {
	req, err := http.NewRequest("GET", releasesURL, nil)
	if err != nil {
		return "", updateAsset{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return "", updateAsset{}, errors.New("Impossible de joindre GitHub.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", updateAsset{}, errors.New("Aucune version publique trouvée sur GitHub.")
	}
	if resp.StatusCode != http.StatusOK {
		return "", updateAsset{}, fmt.Errorf("GitHub a répondu HTTP %d.", resp.StatusCode)
	}
	var release struct {
		Tag    string        `json:"tag_name"`
		Assets []updateAsset `json:"assets"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release); err != nil {
		return "", updateAsset{}, errors.New("Version GitHub illisible.")
	}
	if !newerVersion(release.Tag, appVersion) {
		return "", updateAsset{}, nil
	}
	for _, asset := range release.Assets {
		link, err := url.Parse(asset.DownloadURL)
		if err != nil || link.Scheme != "https" || link.Host != "github.com" || link.User != nil ||
			!strings.HasSuffix(link.Path, "/releases/download/"+release.Tag+"/"+releaseAsset) {
			continue
		}
		sum := strings.TrimPrefix(asset.Digest, "sha256:")
		if _, err := hex.DecodeString(sum); asset.Name == releaseAsset && strings.HasPrefix(asset.Digest, "sha256:") &&
			len(sum) == 64 && err == nil && asset.Size > 0 && asset.Size <= maxUpdateSize {
			return release.Tag, asset, nil
		}
	}
	return "", updateAsset{}, errors.New("Le fichier de mise à jour ou son empreinte SHA-256 est absent de la release.")
}

func (u *appUpdater) state() map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return map[string]any{"installed": appVersion, "version": u.version, "working": u.working, "message": u.message}
}

func (u *appUpdater) install(view webview2.WebView) (bool, error) {
	u.mu.Lock()
	if u.working || u.version == "" {
		u.mu.Unlock()
		return false, errors.New("Aucune mise à jour prête à télécharger.")
	}
	asset := u.asset
	u.working = true
	u.message = "Téléchargement de la mise à jour…"
	u.mu.Unlock()
	go func() {
		err := stageUpdate(asset)
		if err == nil {
			view.Dispatch(view.Terminate)
			return
		}
		u.mu.Lock()
		u.working = false
		u.message = err.Error()
		u.mu.Unlock()
	}()
	return true, nil
}

func stageUpdate(asset updateAsset) error {
	target, err := os.Executable()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), ".rocket-ladder-update-*.exe")
	if err != nil {
		return errors.New("Déplace Rocket Ladder dans un dossier où tu peux écrire.")
	}
	staged := f.Name()
	handedOff := false
	defer func() {
		if !handedOff {
			_ = os.Remove(staged)
		}
	}()
	resp, err := updateHTTP.Get(asset.DownloadURL)
	if err != nil {
		_ = f.Close()
		return errors.New("Le téléchargement a échoué.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = f.Close()
		return fmt.Errorf("Téléchargement indisponible (HTTP %d).", resp.StatusCode)
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, asset.Size+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n != asset.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), strings.TrimPrefix(asset.Digest, "sha256:")) {
		return errors.New("Le fichier téléchargé n’a pas passé la vérification d’intégrité.")
	}
	child := exec.Command(staged, "--apply-update", strconv.Itoa(os.Getpid()), filepath.Base(target))
	if err = child.Start(); err != nil {
		return fmt.Errorf("Installation indisponible : %w", err)
	}
	handedOff = true
	_ = child.Process.Release()
	return nil
}

func applyUpdate(pid, name string) error {
	source, err := os.Executable()
	if err != nil {
		return err
	}
	if !isUpdateFile(filepath.Base(source)) || filepath.Base(name) != name || !strings.EqualFold(filepath.Ext(name), ".exe") || isUpdateFile(name) {
		return errors.New("Chemin de mise à jour invalide.")
	}
	parent, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || parent == 0 {
		return errors.New("Identifiant de processus invalide.")
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(parent))
	if err == nil {
		event, waitErr := windows.WaitForSingleObject(handle, 20000)
		_ = windows.CloseHandle(handle)
		if waitErr != nil || event != windows.WAIT_OBJECT_0 {
			return errors.New("Rocket Ladder ne s’est pas fermé.")
		}
	} else if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return err
	}
	dir := filepath.Dir(source)
	target := filepath.Join(dir, name)
	next, err := os.CreateTemp(dir, ".rocket-ladder-next-*.exe")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	from, err := os.Open(source)
	if err != nil {
		_ = next.Close()
		return err
	}
	_, err = io.Copy(next, from)
	_ = from.Close()
	if closeErr := next.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	backup := next.Name() + ".backup"
	if err = os.Rename(target, backup); err != nil {
		return err
	}
	if err = os.Rename(next.Name(), target); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("%v. Ancienne version : %s", err, backup)
		}
		return err
	}
	child := exec.Command(target, "--cleanup-update", filepath.Base(source))
	if err = child.Start(); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("%v. Ancienne version : %s", err, backup)
		}
		return err
	}
	_ = child.Process.Release()
	_ = os.Remove(backup)
	return nil
}

func isUpdateFile(name string) bool {
	return filepath.Base(name) == name && strings.HasPrefix(name, ".rocket-ladder-update-") && filepath.Ext(name) == ".exe"
}

func cleanUpdate(name string) {
	if !isUpdateFile(name) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	path := filepath.Join(filepath.Dir(exe), name)
	for range 15 {
		if err := os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
