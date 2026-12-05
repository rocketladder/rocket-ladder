//go:build windows && !server

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed ui
var ui embed.FS

type Desktop struct {
	mu                        sync.Mutex
	file, loopback, localKey  string
	community, communityError string
	communityLoading          bool
	Session                   Credentials
	clipPremiumUntil          int64
	lastCardFolder            string
	View                      webview2.WebView
	game                      GameState
	account                   Account
	detectionMessage          string
	rankedMatch               string
	live                      bool
}
type Credentials struct{ URL, Token string }

type serviceError struct {
	status  int
	message string
}

func (e *serviceError) Error() string { return e.message }

var netClient = &http.Client{Timeout: 14 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (d *Desktop) URL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" || raw == "local" {
		return d.loopback, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Renseigne l’adresse HTTPS de ton serveur communautaire.")
	}
	return raw, nil
}
func (d *Desktop) request(ctx context.Context, base, path, token string, data any) (json.RawMessage, error) {
	var stream io.Reader
	method := "GET"
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		stream = bytes.NewReader(b)
		method = "POST"
	}
	r, err := http.NewRequestWithContext(ctx, method, base+"/api/"+path, stream)
	if err != nil {
		return nil, err
	}
	if data != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if base == d.loopback {
		r.Header.Set("X-Rocket-Ladder-Local", d.localKey)
	}
	res, err := netClient.Do(r)
	if err != nil {
		return nil, errors.New("Le service Rocket Ladder est indisponible.")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
		var p struct{ Error string }
		_ = json.Unmarshal(raw, &p)
		if p.Error == "" {
			p.Error = "Requête refusée par le service."
		}
		return nil, &serviceError{status: res.StatusCode, message: p.Error}
	}
	if !json.Valid(raw) {
		return nil, errors.New("Réponse Rocket Ladder invalide.")
	}
	return raw, nil
}
func (d *Desktop) sessionRequest(route string, data any) (json.RawMessage, error) {
	d.mu.Lock()
	s, community := d.Session, d.community
	d.mu.Unlock()
	if community == "" || s.Token == "" || s.URL != community {
		return nil, errors.New("Connecte ton compte à Rocket Ladder.")
	}
	base, err := d.URL(s.URL)
	if err != nil {
		return nil, err
	}
	return d.request(context.Background(), base, route, s.Token, data)
}
func (d *Desktop) saveSession(rawURL, token string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if strings.TrimSpace(rawURL) == "" {
		rawURL = "local"
	}
	d.Session = Credentials{rawURL, token}
	d.clipPremiumUntil = 0
	d.account = Account{}
	d.detectionMessage = ""
	d.live = false
	d.rankedMatch = ""
	raw, _ := json.Marshal(d.Session)
	encoded, err := protect(raw, true)
	if err == nil {
		_ = os.WriteFile(d.file, encoded, 0600)
	}
}
func (d *Desktop) authenticate(detail map[string]any) (bool, error) {
	d.mu.Lock()
	address := d.community
	d.mu.Unlock()
	if address == "" {
		return false, errors.New("Le service Rocket Ladder n’est pas encore disponible.")
	}
	base, err := d.URL(address)
	if err != nil {
		return false, err
	}
	b, err := d.request(context.Background(), base, "login", "", detail)
	if err != nil {
		return false, err
	}
	var value struct{ Token string }
	if json.Unmarshal(b, &value) != nil || value.Token == "" {
		return false, errors.New("Session invalide.")
	}
	d.saveSession(address, value.Token)
	return true, nil
}
func (d *Desktop) passwordRecovery(detail map[string]string) (json.RawMessage, error) {
	d.mu.Lock()
	address := d.community
	d.mu.Unlock()
	if address == "" {
		return nil, errors.New("Le service Rocket Ladder n’est pas disponible.")
	}
	return d.request(context.Background(), address, "password/staff-confirm", "", detail)
}

func (d *Desktop) serviceInfo(address string) (json.RawMessage, error) {
	if address == "" {
		d.mu.Lock()
		address = d.Session.URL
		d.mu.Unlock()
	}
	base, err := d.URL(address)
	if err != nil {
		return nil, err
	}
	return d.request(context.Background(), base, "info", "", nil)
}

func (d *Desktop) oauth(address, provider string) (bool, error) {
	return d.externalLogin(address, provider, "", false)
}

func (d *Desktop) oauthLink(provider string) (bool, error) {
	d.mu.Lock()
	session := d.Session
	d.mu.Unlock()
	if session.Token == "" {
		return false, errors.New("Connecte ton profil Rocket Ladder.")
	}
	return d.externalLogin(session.URL, provider, session.Token, true)
}

func (d *Desktop) externalLogin(address, provider, bearer string, link bool) (bool, error) {
	if strings.TrimSpace(address) == "" || address == "local" {
		return false, errors.New("Tu es en mode local. Renseigne l’adresse HTTPS du serveur Rocket Ladder sur l’écran de connexion. En local, utilise la connexion par e-mail.")
	}
	base, err := d.URL(address)
	if err != nil {
		return false, err
	}
	raw, err := d.request(context.Background(), base, "oauth/start", bearer, map[string]any{"provider": provider, "link": link})
	if err != nil {
		return false, err
	}
	var start struct{ URL, Code string }
	if json.Unmarshal(raw, &start) != nil || start.Code == "" || !openExternal(start.URL) {
		return false, errors.New("Impossible d’ouvrir la connexion externe.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			continue
		case <-time.After(2 * time.Second):
		}
		raw, err = d.request(ctx, base, "oauth/poll", "", map[string]string{"code": start.Code})
		if err != nil {
			return false, err
		}
		var progress struct {
			Token   string
			Pending bool
			Linked  bool
		}
		if json.Unmarshal(raw, &progress) != nil {
			return false, errors.New("Connexion invalide.")
		}
		if progress.Linked && link {
			return true, nil
		}
		if progress.Token != "" {
			d.saveSession(address, progress.Token)
			return true, nil
		}
	}
	return false, errors.New("Connexion externe expirée.")
}
func (d *Desktop) saveFounderCard(encoded string) (string, error) {
	data, err := d.dashboard()
	if err != nil {
		return "", err
	}
	var summary struct{ Profile struct{ Founder FounderPack } }
	if json.Unmarshal(data, &summary) != nil || !summary.Profile.Founder.Active {
		return "", errors.New("Le Pack Fondateur est nécessaire.")
	}
	if len(encoded) > 4<<20 {
		return "", errors.New("Carte trop volumineuse.")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("Carte PNG illisible.")
	}
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width != 1200 || config.Height != 675 {
		return "", errors.New("Dimensions de carte invalides.")
	}
	name := "Rocket-Ladder-" + time.Now().Format("2006-01-02_15-04-05") + "-" + secret(3) + ".png"
	pictures, _ := windows.KnownFolderPath(windows.FOLDERID_Pictures, 0)
	fallback := filepath.Join(filepath.Dir(d.file), "Cartes")
	dirs := []string{fallback}
	if pictures != "" {
		dirs = append([]string{filepath.Join(pictures, "Rocket Ladder")}, dirs...)
	}
	for _, dir := range dirs {
		if err = os.MkdirAll(dir, 0700); err != nil {
			continue
		}
		out := filepath.Join(dir, name)
		if err = os.WriteFile(out, raw, 0600); err != nil {
			continue
		}
		d.mu.Lock()
		d.lastCardFolder = dir
		d.mu.Unlock()
		return out, nil
	}
	return "", fmt.Errorf("Impossible d’enregistrer la carte dans Images ou dans le dossier Rocket Ladder : %w", err)
}

func (d *Desktop) openFounderCards() bool {
	d.mu.Lock()
	dir := d.lastCardFolder
	d.mu.Unlock()
	if dir == "" {
		return false
	}
	return openCapturePath(dir)
}

func (d *Desktop) captureAccess() (bool, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Session.Token != "" && d.Session.URL == d.community, d.clipPremiumUntil > now()
}

func (d *Desktop) setClipEntitlementLocked(active bool, expires int64) {
	d.clipPremiumUntil = 0
	if active {
		d.clipPremiumUntil = now() + 35
		if expires > 0 {
			d.clipPremiumUntil = min(d.clipPremiumUntil, expires)
		}
	}
}

func (d *Desktop) pollCaptureAccess(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		d.mu.Lock()
		session, community := d.Session, d.community
		d.mu.Unlock()
		if session.Token != "" && session.URL == community {
			raw, err := d.request(ctx, session.URL, "clip-entitlement", session.Token, nil)
			var pack struct {
				Active    bool
				ExpiresAt int64 `json:"expires_at"`
			}
			if err == nil && json.Unmarshal(raw, &pack) == nil {
				d.mu.Lock()
				if d.Session == session {
					d.setClipEntitlementLocked(pack.Active, pack.ExpiresAt)
				}
				d.mu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *Desktop) dashboard() (json.RawMessage, error) {
	d.mu.Lock()
	session := d.Session
	d.mu.Unlock()
	data, err := d.sessionRequest("dashboard", nil)
	var rejection *serviceError
	if errors.As(err, &rejection) && rejection.status == http.StatusUnauthorized {
		d.mu.Lock()
		if d.Session == session {
			d.clearSessionLocked()
		}
		d.mu.Unlock()
	}
	if err == nil {
		var summary struct {
			Profile struct {
				Game    Account
				Live    bool
				Founder FounderPack
			}
			Match *struct{ ID string }
		}
		if json.Unmarshal(data, &summary) == nil {
			d.mu.Lock()
			if d.Session == session {
				d.account, d.live = summary.Profile.Game, summary.Profile.Live
				d.rankedMatch = ""
				if summary.Match != nil {
					d.rankedMatch = summary.Match.ID
				}
				d.setClipEntitlementLocked(summary.Profile.Founder.Active, summary.Profile.Founder.ExpiresAt)
			}
			d.mu.Unlock()
		}
	}
	return data, err
}
func (d *Desktop) detectGameAccount(ctx context.Context, candidate Account) {
	d.mu.Lock()
	session, current, community := d.Session, d.account, d.community
	d.mu.Unlock()
	if community == "" || session.URL != community || session.Token == "" || current == candidate {
		return
	}
	base, err := d.URL(session.URL)
	if err == nil {
		_, err = d.request(ctx, base, "action", session.Token, Action{
			Action: "link-account", Platform: candidate.Platform, ID: candidate.ID, Handle: candidate.Handle,
		})
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Session != session {
		return
	}
	if err != nil {
		d.detectionMessage = err.Error()
		return
	}
	d.detectionMessage = ""
	d.account = candidate
}

func (d *Desktop) confirmGameAccount(expected string) (bool, error) {
	d.mu.Lock()
	candidate := d.game.Candidate
	d.mu.Unlock()
	if candidate.ID == "" || accountKey(candidate) != expected {
		return false, errors.New("Le compte affiché a changé. Vérifie que tu es toujours seul dans le match.")
	}
	_, err := d.sessionRequest("action", Action{
		Action: "link-account", Platform: candidate.Platform, ID: candidate.ID, Handle: candidate.Handle,
	})
	return err == nil, err
}

func (d *Desktop) logout() bool {
	_, _ = d.sessionRequest("action", Action{Action: "logout"})
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clearSessionLocked()
	return true
}

func (d *Desktop) clearSessionLocked() {
	d.Session = Credentials{}
	d.clipPremiumUntil = 0
	d.account = Account{}
	d.detectionMessage = ""
	d.live = false
	d.rankedMatch = ""
	_ = os.Remove(d.file)
}
func protect(input []byte, encrypt bool) ([]byte, error) {
	if len(input) == 0 {
		return nil, errors.New("Session absente.")
	}
	source := windows.DataBlob{Size: uint32(len(input)), Data: &input[0]}
	var result windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&source, nil, nil, 0, nil, 1, &result)
	} else {
		err = windows.CryptUnprotectData(&source, nil, nil, 0, nil, 1, &result)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(result.Data))))
	return append([]byte(nil), unsafe.Slice(result.Data, int(result.Size))...), nil
}
func openExternal(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Hostname() {
	case "www.paypal.com", "paypal.com", "paypal.me", "www.paypal.me", "accounts.google.com", "www.facebook.com", "www.epicgames.com", "steamcommunity.com", "www.microsoft.com", "developer.microsoft.com", "www.rocketleague.com":
	default:
		return false
	}
	action := windows.StringToUTF16Ptr("open")
	p, err := windows.UTF16PtrFromString(u.String())
	if err != nil {
		return false
	}
	value, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(action)), uintptr(unsafe.Pointer(p)), 0, 0, 1)
	return value > 32
}

func warn(text string) {
	windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Rocket Ladder"))), 0x10)
}
func rocketRunning() bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	p := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &p); err == nil; err = windows.Process32Next(snapshot, &p) {
		if strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), "RocketLeague.exe") {
			return true
		}
	}
	return false
}

func main() {
	runtime.LockOSThread()
	if len(os.Args) == 4 && os.Args[1] == "--apply-update" {
		if err := applyUpdate(os.Args[2], os.Args[3]); err != nil {
			warn(err.Error())
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--cleanup-update" {
		go cleanUpdate(os.Args[2])
	}
	instance, mutexErr := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("Local\\RocketLadder-Studio"))
	if instance != 0 {
		defer windows.CloseHandle(instance)
	}
	if errors.Is(mutexErr, windows.ERROR_ALREADY_EXISTS) {
		warn("Rocket Ladder est déjà ouvert. Cherche son icône près de l’horloge Windows.")
		return
	}
	root, err := os.UserConfigDir()
	if err != nil {
		warn("Dossier Windows introuvable.")
		return
	}
	root = filepath.Join(root, "RocketLadder-Studio")
	if os.MkdirAll(root, 0700) != nil {
		warn("Impossible de préparer Rocket Ladder.")
		return
	}
	db, err := openStore(filepath.Join(root, "ladder.json"))
	if err != nil {
		warn("Impossible de lire la base Rocket Ladder.")
		return
	}
	mux := http.NewServeMux()
	apiMux := http.NewServeMux()
	newAPI(db, true, "").route(apiMux)
	var key [16]byte
	if _, err = rand.Read(key[:]); err != nil {
		return
	}
	localKey := hex.EncodeToString(key[:])
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Rocket-Ladder-Local") != localKey {
			http.NotFound(w, r)
			return
		}
		apiMux.ServeHTTP(w, r)
	}))
	prefix := "/" + secret(18) + "/"
	content, _ := fs.Sub(ui, "ui")
	files := http.FileServer(http.FS(content))
	mux.Handle(prefix, http.StripPrefix(prefix, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; object-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'")
		files.ServeHTTP(w, r)
	})))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		warn("Impossible d’ouvrir l’interface locale.")
		return
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 4 * time.Second}
	defer server.Close()
	go server.Serve(listener)
	view := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: filepath.Join(root, "WebView2"),
		WindowOptions: webview2.WindowOptions{Title: "Rocket Ladder Studio", Width: 1350, Height: 900, Center: true, IconId: 1}})
	if view == nil {
		warn("Installe Microsoft Edge WebView2 Runtime pour ouvrir Rocket Ladder.")
		return
	}
	defer view.Destroy()
	d := &Desktop{file: filepath.Join(root, "session.bin"), loopback: "http://" + listener.Addr().String(), localKey: localKey, View: view}
	if encrypted, err := os.ReadFile(d.file); err == nil {
		if plain, err := protect(encrypted, false); err == nil {
			_ = json.Unmarshal(plain, &d.Session)
		}
	}
	if origin, err := communityOrigin(d.Session.URL); err == nil && len(d.Session.Token) == 43 {
		d.Session.URL = origin
		d.community = origin
	} else {
		d.findCommunity()
	}
	clips := newRecorder(root)
	defer clips.stop()
	hotkeySave = clips.captureHotkey
	updater := &appUpdater{}
	_, _ = updater.check()
	for key, fn := range map[string]any{
		"ladderAuth": d.authenticate, "ladderCommunityCheck": d.findCommunity, "ladderState": d.dashboard, "ladderLogout": d.logout,
		"ladderEnableStats": enableLocalStats, "ladderConfirmGameAccount": d.confirmGameAccount,
		"ladderUpdateCheck":      updater.check,
		"ladderUpdateState":      updater.state,
		"ladderUpdateInstall":    func() (bool, error) { return updater.install(view) },
		"ladderStyleFounderClip": func(name, placement string) (bool, error) { return d.styleFounderClip(clips, name, placement) },
		"ladderSaveFounderCard":  d.saveFounderCard,
		"ladderOpenFounderCards": d.openFounderCards,
		"ladderPublicProfile": func(id string) (json.RawMessage, error) {
			return d.sessionRequest("social/profile?id="+url.QueryEscape(id), nil)
		},
		"ladderSocial": func(query, peer string) (json.RawMessage, error) {
			return d.sessionRequest("social?q="+url.QueryEscape(query)+"&peer="+url.QueryEscape(peer), nil)
		},
		"ladderSupport": func(id string) (json.RawMessage, error) {
			return d.sessionRequest("support?id="+url.QueryEscape(id), nil)
		},
		"ladderInbox": func() (json.RawMessage, error) { return d.sessionRequest("social/inbox", nil) },
		"ladderTyping": func(peer string, active bool) (json.RawMessage, error) {
			return d.sessionRequest("social/typing", map[string]any{"peer": peer, "active": active})
		},
		"ladderPresence": func() (json.RawMessage, error) {
			status := ""
			if rocketRunning() {
				status = "open"
				d.mu.Lock()
				if d.game.Status == "Match en cours" {
					status = "match"
				}
				d.mu.Unlock()
			}
			return d.sessionRequest("presence", map[string]string{"game": status})
		},
		"ladderPasswordRecovery": d.passwordRecovery,
		"ladderOwnerPlayers": func(query string) (json.RawMessage, error) {
			return d.sessionRequest("staff/players?q="+url.QueryEscape(query), nil)
		},
		"ladderAction":    func(a map[string]any) (json.RawMessage, error) { return d.sessionRequest("action", a) },
		"ladderOpen":      openExternal,
		"ladderClipState": clips.state,
		"ladderClipSave":  clips.save, "ladderClipOpen": clips.open,
		"ladderClipKey": func(combo string) (bool, error) { err := clips.hotkey(view, combo); return err == nil, err },
		"ladderQuit":    func() bool { view.Terminate(); return true },
		"ladderStatus": func() map[string]any {
			d.mu.Lock()
			defer d.mu.Unlock()
			return map[string]any{"signed": d.community != "" && d.Session.URL == d.community && d.Session.Token != "", "community": d.community != "", "communityLoading": d.communityLoading, "communityError": d.communityError, "game": d.game, "process": rocketRunning(), "detectionError": d.detectionMessage}
		},
	} {
		if view.Bind(key, fn) != nil {
			warn("Impossible d’ouvrir l’interface.")
			return
		}
	}
	installTray(view)
	if err := clips.hotkey(view, clips.key); err != nil {
		clips.status = err.Error()
	}
	view.Navigate(d.loopback + prefix)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.pollCaptureAccess(ctx)
	go clips.watchGame(ctx, d.captureAccess)
	var lastDetection time.Time
	var lastCandidate Account
	go track(ctx, "ws://127.0.0.1:49124", func() Account { d.mu.Lock(); defer d.mu.Unlock(); return d.account },
		func(candidate Account) {
			if lastCandidate == candidate && time.Since(lastDetection) < 8*time.Second {
				return
			}
			lastCandidate, lastDetection = candidate, time.Now()
			d.detectGameAccount(ctx, candidate)
		},
		func(g GameState) { d.mu.Lock(); d.game = g; d.mu.Unlock() },
		func(a Action) {
			d.mu.Lock()
			live, match := d.live, d.rankedMatch
			d.mu.Unlock()
			if a.Action == "live" && !live {
				return
			}
			if a.Action == "game-evidence" {
				if match == "" {
					return
				}
				a.ID = match
			}
			_, _ = d.sessionRequest("action", a)
		})
	view.Run()
}
