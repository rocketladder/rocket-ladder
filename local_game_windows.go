//go:build windows && !server

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

func rocketPath() (string, error) {
	handle, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(handle, &entry); err == nil; err = windows.Process32Next(handle, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "RocketLeague.exe") {
			continue
		}
		process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if err != nil {
			return "", errors.New("Windows ne permet pas de lire l’emplacement de Rocket League.")
		}
		defer windows.CloseHandle(process)
		buffer := make([]uint16, 32768)
		size := uint32(len(buffer))
		if err = windows.QueryFullProcessImageName(process, 0, &buffer[0], &size); err != nil {
			return "", err
		}
		return windows.UTF16ToString(buffer[:size]), nil
	}
	return "", errors.New("Lance d’abord Rocket League depuis Steam ou Epic Games.")
}
func enableLocalStats() (bool, error) {
	path, err := rocketPath()
	if err != nil {
		return false, err
	}
	root := filepath.Dir(path)
	for i := 0; i < 5; i++ {
		dir := filepath.Join(root, "TAGame", "Config")
		if info, e := os.Stat(dir); e == nil && info.IsDir() {
			return updateLocalConfig(dir)
		}
		parent := filepath.Dir(root)
		if parent == root {
			break
		}
		root = parent
	}
	return false, errors.New("Dossier TAGame/Config introuvable. Ouvre le dossier d’installation de Rocket League.")
}
func updateLocalConfig(dir string) (bool, error) {
	config := filepath.Join(dir, "TAStatsAPI.ini")
	raw, err := os.ReadFile(config)
	exists := err == nil
	if errors.Is(err, os.ErrNotExist) {
		config = filepath.Join(dir, "DefaultStatsAPI.ini")
		raw, err = os.ReadFile(config)
		exists = err == nil
	}
	if err != nil {
		return false, errors.New("Configuration Stats API inaccessible. Vérifie le dossier TAGame/Config.")
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return false, errors.New("Encodage du fichier INI non pris en charge. Active la Stats API manuellement depuis le guide.")
	}
	edited := statsINI(string(raw))
	if exists && edited == string(raw) {
		return true, nil
	}
	file, err := os.CreateTemp(dir, "RocketLadder-*.ini")
	if err != nil {
		return false, errors.New("Installation protégée par Windows. Modifie TAStatsAPI.ini avec un compte qui peut écrire dans le dossier du jeu.")
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err = file.WriteString(edited); err != nil {
		_ = file.Close()
		return false, err
	}
	if err = file.Close(); err != nil {
		return false, err
	}
	if err = os.Rename(tmp, config); err != nil {
		return false, errors.New("Impossible d’enregistrer TAStatsAPI.ini. Vérifie les droits sur le dossier du jeu.")
	}
	return true, nil
}
