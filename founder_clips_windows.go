//go:build windows && !server

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func (d *Desktop) styleFounderClip(c *ClipRecorder, name, placement string) (bool, error) {
	if !founderClipName.MatchString(name) || (placement != "intro" && placement != "outro") {
		return false, errors.New("Sélectionne un clip et un emplacement valides.")
	}
	data, err := d.dashboard()
	if err != nil {
		return false, err
	}
	var summary struct {
		Profile struct {
			Name    string
			Founder FounderPack
		}
	}
	if json.Unmarshal(data, &summary) != nil || !summary.Profile.Founder.Active {
		return false, errors.New("Le Pack Fondateur est nécessaire.")
	}
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return false, errors.New("Un export est déjà en cours.")
	}
	c.busy = true
	c.status = "Export de l’habillage…"
	c.mu.Unlock()
	go func() {
		err := c.exportFounderClip(name, placement, summary.Profile.Name, summary.Profile.Founder)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.busy = false
		c.status = "Copie du clip avec habillage enregistrée."
		if err != nil {
			c.status = err.Error()
		}
	}()
	return true, nil
}

func (c *ClipRecorder) exportFounderClip(name, placement, player string, pack FounderPack) error {
	ffmpeg := ffmpegPath()
	if ffmpeg == "" {
		return errors.New("FFmpeg est requis pour exporter cet habillage.")
	}
	source := filepath.Join(c.folder, name)
	if _, err := os.Stat(source); err != nil {
		return errors.New("Clip introuvable sur ce PC.")
	}
	work, err := os.MkdirTemp("", "rocket-ladder-card-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	font, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "Fonts", "segoeui.ttf"))
	if err != nil {
		return errors.New("La police Windows de l’habillage est introuvable.")
	}
	if err = os.WriteFile(filepath.Join(work, "segoe.ttf"), font, 0600); err != nil {
		return err
	}
	label := fmt.Sprintf("%s\nFondateur #%03d", player, pack.Number)
	if err = os.WriteFile(filepath.Join(work, "player.txt"), []byte(label), 0600); err != nil {
		return err
	}
	colors := map[string]string{"moon": "171633", "cyan": "083949", "chrome": "45152D", "gold": "302410", "winter": "103046", "halloween": "331C3D", "spring": "213E37"}
	color := colors[pack.Intro]
	if color == "" {
		color = "14203B"
	}
	order := "[card][game]"
	if placement == "outro" {
		order = "[game][card]"
	}
	const card = "[1:v]format=yuv420p,setsar=1,drawtext=fontfile=segoe.ttf:text=ROCKET LADDER:fontsize=72:fontcolor=white:x=(w-tw)/2:y=220,drawtext=fontfile=segoe.ttf:textfile=player.txt:expansion=none:fontsize=43:fontcolor=white:x=(w-tw)/2:y=350[card]"
	filter := "[0:v]scale=1280:720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30,format=yuv420p[game];" + card + ";" + order + "concat=n=2:v=1:a=0[v]"
	filename := time.Now().Format("2006-01-02_15-04-05") + "-" + secret(3) + ".mp4"
	dest := filepath.Join(c.folder, filename)
	partial := filepath.Join(c.folder, "."+filename)
	defer os.Remove(partial)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-loglevel", "error", "-nostdin", "-y", "-i", source, "-f", "lavfi", "-i", "color=c=0x"+color+":s=1280x720:r=30:d=2", "-filter_complex", filter, "-map", "[v]", "-an", "-c:v", "libx264", "-preset", "fast", "-pix_fmt", "yuv420p", "-movflags", "+faststart", partial)
	cmd.Dir = work
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		return errors.New("FFmpeg n’a pas pu générer l’habillage. Ton clip original est disponible.")
	}
	return os.Rename(partial, dest)
}
