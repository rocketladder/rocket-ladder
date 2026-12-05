//go:build windows && !server

package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const hotkeyID = 4372

var hotkeySave func()
var segmentName = regexp.MustCompile(`^part-[0-9]{2}\.ts$`)

type ClipRecorder struct {
	mu                    sync.Mutex
	config, cache, folder string
	key                   string
	cmd                   *exec.Cmd
	work                  string
	busy                  bool
	status                string
	window                uintptr
	quality               clipQuality
	nextStart             time.Time
}
type ClipInfo struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
	Size int64  `json:"size"`
}

func newRecorder(root string) *ClipRecorder {
	home, err := windows.KnownFolderPath(windows.FOLDERID_Videos, 0)
	if err != nil {
		home = root
	}
	c := &ClipRecorder{config: filepath.Join(root, "capture.json"), cache: filepath.Join(root, "buffer"), folder: filepath.Join(home, "Rocket Ladder"), key: "F8", status: "Capture arrêtée"}
	if raw, err := os.ReadFile(c.config); err == nil {
		var k string
		if json.Unmarshal(raw, &k) == nil {
			if _, _, err := parseHotkey(k); err == nil && !strings.Contains(k, "+") {
				c.key = k
			}
		}
	}
	return c
}
func parseHotkey(combo string) (uintptr, uintptr, error) {
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(combo)), "+")
	var mods, key uintptr
	for _, part := range parts {
		switch part {
		case "CTRL":
			mods |= 2
		case "SHIFT":
			mods |= 4
		case "ALT":
			mods |= 1
		case "WIN":
			mods |= 8
		default:
			if key != 0 {
				return 0, 0, errors.New("Un raccourci contient une seule touche principale.")
			}
			if len(part) == 1 && ((part[0] >= 'A' && part[0] <= 'Z') || (part[0] >= '0' && part[0] <= '9')) {
				key = uintptr(part[0])
				continue
			}
			var number int
			if _, err := fmt.Sscanf(part, "F%d", &number); err == nil && number >= 1 && number <= 12 && part == fmt.Sprintf("F%d", number) {
				key = uintptr(0x70 + number - 1)
				continue
			}
			return 0, 0, errors.New("Utilise une lettre, un chiffre ou une touche de F1 à F12.")
		}
	}
	if key == 0 {
		return 0, 0, errors.New("Choisis une lettre, un chiffre ou une touche de F1 à F12.")
	}
	return mods | 0x4000, key, nil
}
func (c *ClipRecorder) hotkey(view webview2.WebView, combo string) error {
	mods, key, err := parseHotkey(combo)
	if err != nil {
		return err
	}
	// WebView invokes bindings on the window thread. Waiting on Dispatch here
	// would prevent that same thread from registering the hotkey.
	hwnd := uintptr(view.Window())
	unregister := user32.NewProc("UnregisterHotKey")
	register := user32.NewProc("RegisterHotKey")
	c.mu.Lock()
	old := c.key
	c.mu.Unlock()
	previous, _, _ := unregister.Call(hwnd, hotkeyID)
	ok, _, _ := register.Call(hwnd, hotkeyID, mods, key)
	if ok == 0 {
		if previous != 0 {
			if oldMods, oldKey, oldErr := parseHotkey(old); oldErr == nil {
				register.Call(hwnd, hotkeyID, oldMods, oldKey)
			}
		}
		return errors.New("Cette touche est déjà utilisée par Windows ou une autre application.")
	}
	c.mu.Lock()
	c.key = combo
	c.mu.Unlock()
	data, _ := json.Marshal(combo)
	_ = os.WriteFile(c.config, data, 0600)
	return nil
}
func ffmpegCandidates() []string {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(exe), "ffmpeg.exe")
		if _, err := os.Stat(path); err == nil {
			candidates = append(candidates, path)
		}
	}
	if path, err := exec.LookPath("ffmpeg.exe"); err == nil {
		candidates = append(candidates, path)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		matches, _ := filepath.Glob(filepath.Join(local, "Microsoft", "WinGet", "Packages", "Gyan.FFmpeg*", "*", "bin", "ffmpeg.exe"))
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		candidates = append(candidates, matches...)
	}
	return candidates
}

func ffmpegPath() string {
	if candidates := ffmpegCandidates(); len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

func captureEncoder() (string, error) {
	candidates := ffmpegCandidates()
	if len(candidates) == 0 {
		return "", errors.New("Installe FFmpeg 8.1 ou plus récent avec la capture gfxcapture.")
	}
	for _, path := range candidates {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		probe := exec.CommandContext(ctx, path, "-hide_banner", "-filters")
		probe.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := probe.Output()
		cancel()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 0 && (fields[0] == "gfxcapture" || len(fields) > 1 && fields[1] == "gfxcapture") {
				return path, nil
			}
		}
	}
	return "", errors.New("FFmpeg est trop ancien ou ne fournit pas gfxcapture. Mets à jour l’encodeur.")
}

var windowSearch struct {
	sync.Mutex
	targets map[uint32]bool
	result  uintptr
}
var findGameWindowCallback = syscall.NewCallback(func(hwnd, lParam uintptr) uintptr {
	if visible, _, _ := user32.NewProc("IsWindowVisible").Call(hwnd); visible == 0 {
		return 1
	}
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if windowSearch.targets[pid] {
		windowSearch.result = hwnd
		return 0
	}
	return 1
})

func gameWindow() uintptr {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snapshot)
	p := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	targets := map[uint32]bool{}
	for err = windows.Process32First(snapshot, &p); err == nil; err = windows.Process32Next(snapshot, &p) {
		if strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), "RocketLeague.exe") {
			targets[p.ProcessID] = true
		}
	}
	if len(targets) == 0 {
		return 0
	}
	windowSearch.Lock()
	defer windowSearch.Unlock()
	windowSearch.targets, windowSearch.result = targets, 0
	user32.NewProc("EnumWindows").Call(findGameWindowCallback, 0)
	return windowSearch.result
}

type clipQuality struct{ width, height, fps int }

func captureQuality(premium bool) clipQuality {
	if premium {
		return clipQuality{1920, 1080, 60}
	}
	return clipQuality{1280, 720, 30}
}

func (c *ClipRecorder) watchGame(ctx context.Context, enabled func() (bool, bool)) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		allow, premium := enabled()
		var hwnd uintptr
		if allow {
			hwnd = gameWindow()
		}
		c.syncGame(hwnd, captureQuality(premium))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *ClipRecorder) syncGame(hwnd uintptr, quality clipQuality) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hwnd == 0 {
		if c.cmd != nil {
			c.stopLocked()
		}
		if !c.busy {
			c.status = "Démarrage automatique au lancement de Rocket League."
		}
		c.window = 0
		return
	}
	if c.cmd != nil && c.window == hwnd && c.quality == quality {
		return
	}
	if c.busy {
		return
	}
	if c.cmd != nil {
		c.stopLocked()
	}
	if c.window == hwnd && c.quality == quality && time.Now().Before(c.nextStart) {
		return
	}
	c.window, c.quality = hwnd, quality
	c.nextStart = time.Now().Add(10 * time.Second)
	if _, err := c.startLocked(hwnd, quality); err != nil {
		c.status = err.Error()
	}
}

func (c *ClipRecorder) startLocked(hwnd uintptr, q clipQuality) (bool, error) {
	ffmpeg, err := captureEncoder()
	if err != nil {
		return false, err
	}
	audio, format, err := startLoopback()
	if err != nil {
		return false, err
	}
	defer audio.Close()
	if err := os.MkdirAll(c.cache, 0700); err != nil {
		return false, err
	}
	work, err := os.MkdirTemp(c.cache, "capture-")
	if err != nil {
		return false, err
	}
	log, err := os.Create(filepath.Join(work, "capture.log"))
	if err != nil {
		_ = os.RemoveAll(work)
		return false, err
	}
	fps := fmt.Sprint(q.fps)
	video := fmt.Sprintf("gfxcapture=hwnd=%d:capture_cursor=0:max_framerate=%d:width=%d:height=%d:resize_mode=scale_aspect,hwdownload,format=bgra,setpts=PTS-STARTPTS,fps=%d,format=yuv420p[v]",
		hwnd, q.fps, q.width, q.height, q.fps)
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-thread_queue_size", "64", "-f", format.encoding, "-ar", fmt.Sprint(format.rate), "-ac", fmt.Sprint(format.channels),
		"-probesize", "32", "-analyzeduration", "0", "-i", "pipe:0",
		"-filter_complex", video, "-map", "[v]", "-map", "0:a:0", "-c:a", "aac", "-b:a", "160k", "-ac", "2", "-shortest",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-g", fps, "-keyint_min", fps, "-sc_threshold", "0", "-f", "segment", "-segment_time", "1", "-segment_wrap", "45",
		"-segment_list_size", "42", "-segment_list_flags", "+live", "-segment_list_type", "csv", "-segment_list", "segments.csv",
		"-segment_format", "mpegts", "-reset_timestamps", "1", "part-%02d.ts")
	cmd.Stdin = audio
	cmd.Dir = work
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		_ = log.Close()
		_ = os.RemoveAll(work)
		return false, err
	}
	c.cmd, c.work, c.status = cmd, work, "Tampon actif · image Rocket League et son de la sortie Windows"
	go func() {
		err := cmd.Wait()
		_ = log.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.cmd == cmd {
			c.cmd = nil
			if err != nil {
				c.status = "Capture interrompue. Vérifie le mode fenêtré ou sans bordure."
				if output, readErr := os.ReadFile(filepath.Join(work, "capture.log")); readErr == nil {
					lines := strings.Split(strings.TrimSpace(string(output)), "\n")
					if last := trim(lines[len(lines)-1], 240); last != "" {
						c.status += " FFmpeg · " + last
					}
				}
			} else {
				c.status = "Capture arrêtée"
			}
		}
		if !c.busy {
			_ = os.RemoveAll(work)
		}
	}()
	return true, nil
}
func (c *ClipRecorder) stop() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
	return true
}

func (c *ClipRecorder) stopLocked() {
	if c.cmd != nil {
		_ = c.cmd.Process.Kill()
		c.cmd = nil
	}
	c.status = "Capture arrêtée"
}

func (c *ClipRecorder) captureHotkey() {
	c.mu.Lock()
	running, busy := c.cmd != nil, c.busy
	c.mu.Unlock()
	if busy {
		return
	}
	if !running {
		return
	}
	if _, err := c.save(); err != nil {
		c.mu.Lock()
		if !c.busy {
			c.status = err.Error()
		}
		c.mu.Unlock()
	}
}

func (c *ClipRecorder) save() (ClipInfo, error) {
	c.mu.Lock()
	if c.cmd == nil || c.busy {
		c.mu.Unlock()
		return ClipInfo{}, errors.New("La capture automatique se prépare ou un export est déjà en cours.")
	}
	work := c.work
	c.busy = true
	c.status = "Export du clip…"
	c.mu.Unlock()
	var finalErr error
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.busy = false
		if finalErr != nil {
			c.status = finalErr.Error()
		} else {
			c.status = "Clip enregistré dans Mes clips"
		}
		if c.cmd == nil {
			_ = os.RemoveAll(work)
		}
	}()
	clip, err := c.export(work)
	finalErr = err
	if err == nil {
		go func() { windows.NewLazySystemDLL("kernel32.dll").NewProc("Beep").Call(880, 130) }()
	}
	return clip, err
}
func (c *ClipRecorder) export(work string) (ClipInfo, error) {
	src, err := os.Open(filepath.Join(work, "segments.csv"))
	if err != nil {
		return ClipInfo{}, errors.New("Attends quelques secondes que le tampon se remplisse.")
	}
	rows, _ := csv.NewReader(src).ReadAll()
	_ = src.Close()
	if len(rows) < 1 {
		return ClipInfo{}, errors.New("Le tampon enregistre encore ses premiers instants.")
	}
	if len(rows) > 30 {
		rows = rows[len(rows)-30:]
	}
	export, err := os.MkdirTemp(c.cache, "export-")
	if err != nil {
		return ClipInfo{}, err
	}
	defer os.RemoveAll(export)
	var playlist strings.Builder
	count := 0
	for _, row := range rows {
		if len(row) < 1 || !segmentName.MatchString(row[0]) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(work, row[0]))
		if err != nil || len(raw) == 0 {
			continue
		}
		name := fmt.Sprintf("%02d.ts", count)
		if err = os.WriteFile(filepath.Join(export, name), raw, 0600); err != nil {
			return ClipInfo{}, err
		}
		fmt.Fprintf(&playlist, "file '%s'\n", name)
		count++
	}
	if count < 1 {
		return ClipInfo{}, errors.New("Segments de capture insuffisants.")
	}
	if err = os.WriteFile(filepath.Join(export, "concat.txt"), []byte(playlist.String()), 0600); err != nil {
		return ClipInfo{}, err
	}
	if err = os.MkdirAll(c.folder, 0700); err != nil {
		return ClipInfo{}, err
	}
	name := time.Now().Format("2006-01-02_15-04-05") + "-" + secret(3) + ".mp4"
	path := filepath.Join(c.folder, name)
	partial := filepath.Join(c.folder, "."+name)
	defer os.Remove(partial)
	ffmpeg := ffmpegPath()
	if ffmpeg == "" {
		return ClipInfo{}, errors.New("Encodeur FFmpeg introuvable.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-loglevel", "error", "-nostdin", "-y", "-f", "concat", "-safe", "1", "-i", "concat.txt", "-t", "30", "-c", "copy", "-movflags", "+faststart", partial)
	cmd.Dir = export
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err = cmd.Run(); err != nil {
		return ClipInfo{}, errors.New("L’encodeur n’a pas pu assembler le clip.")
	}
	if err = os.Rename(partial, path); err != nil {
		return ClipInfo{}, err
	}
	stat, err := os.Stat(path)
	if err != nil {
		return ClipInfo{}, err
	}
	return ClipInfo{name, stat.ModTime().Unix(), stat.Size()}, nil
}
func (c *ClipRecorder) state() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	clips := []ClipInfo{}
	entries, _ := os.ReadDir(c.folder)
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || strings.ToLower(filepath.Ext(entry.Name())) != ".mp4" {
			continue
		}
		info, err := entry.Info()
		if err == nil {
			clips = append(clips, ClipInfo{entry.Name(), info.ModTime().Unix(), info.Size()})
		}
	}
	sort.SliceStable(clips, func(i, j int) bool { return clips[i].At > clips[j].At })
	if len(clips) > 60 {
		clips = clips[:60]
	}
	return map[string]any{"key": c.key, "status": c.status, "running": c.cmd != nil, "quality": fmt.Sprintf("%dp · %d FPS", c.quality.height, c.quality.fps), "busy": c.busy, "folder": c.folder, "clips": clips, "encoder": ffmpegPath() != ""}
}
func (c *ClipRecorder) open(name string) bool {
	path := c.folder
	if name != "" {
		if name != filepath.Base(name) || strings.ToLower(filepath.Ext(name)) != ".mp4" || strings.ContainsFunc(name, unicode.IsControl) {
			return false
		}
		path = filepath.Join(c.folder, name)
	}
	return openCapturePath(path)
}

func openCapturePath(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	result, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW").
		Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("open"))), uintptr(unsafe.Pointer(p)), 0, 0, 1)
	return result > 32
}
