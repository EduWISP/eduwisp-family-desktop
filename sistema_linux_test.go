// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProprietaLoginctl(t *testing.T) {
	p := proprieta("User=1001\nActive=yes\nLockedHint=no\nType=wayland\nClass=user\n")
	if p["User"] != "1001" || p["Type"] != "wayland" || p["LockedHint"] != "no" {
		t.Errorf("proprietà: %v", p)
	}
}

func TestUidDaStatus(t *testing.T) {
	uid, ok := uidDaStatus("Name:\tfirefox\nUmask:\t0002\nUid:\t1001\t1001\t1001\t1001\nGid:\t1001\n")
	if !ok || uid != 1001 {
		t.Errorf("uid %d %v", uid, ok)
	}
	if _, ok := uidDaStatus("Name:\tx\n"); ok {
		t.Error("senza Uid non c'è utente")
	}
}

func TestNomiDegliInterpreti(t *testing.T) {
	for nome, atteso := range map[string]bool{
		"python3": true, "python3.11": true, "wine64-preloader": true, "bash": true, "gjs": true,
		"shotwell": false, "firefox-esr": false, "steam": false, "nodejs-app": false,
	} {
		if interprete(nome) != atteso {
			t.Errorf("interprete(%q) = %v", nome, !atteso)
		}
	}
	if n := nomeDaInterprete("Terraria.exe", []string{"wine64-preloader", "Z:\\giochi\\Terraria.exe"}); n != "Terraria.exe" {
		t.Errorf("gioco con Wine: %q", n)
	}
	if n := nomeDaInterprete("python3", []string{"/usr/bin/python3", "-O", "/usr/share/app/gioco.py"}); n != "gioco.py" {
		t.Errorf("script Python: %q", n)
	}
}

func TestProgrammiDiSistemaLinux(t *testing.T) {
	for percorso, atteso := range map[string]bool{
		"/usr/bin/gnome-shell":                   true,
		"/usr/libexec/gsd-media-keys":            true,
		"/usr/libexec/gnome-terminal":            false, // alias di gnome-terminal-server
		"/usr/bin/nautilus":                      true,
		"/usr/lib/firefox-esr/firefox-esr":       false,
		"/home/miky/.local/share/Steam/steam":    false,
		"/usr/lib/eduwisp-figlio/eduwisp-figlio": true,
	} {
		if DiSistemaQui(percorso) != atteso {
			t.Errorf("DiSistemaQui(%q) = %v", percorso, !atteso)
		}
	}
}

func TestPercorsoDelProcessoAttuale(t *testing.T) {
	p, err := PercorsoDi(uint32(os.Getpid()))
	mio, _ := os.Executable()
	if err != nil || p != mio {
		t.Errorf("PercorsoDi: %q %v (atteso %q)", p, err, mio)
	}
	if uid, ok := SessioneDi(uint32(os.Getpid())); !ok || uid != uint32(os.Getuid()) {
		t.Errorf("SessioneDi: %d %v", uid, ok)
	}
}

func TestRispostaDellEstensione(t *testing.T) {
	pid, ms, titolo, ok := leggiStatoEstensione("(uint32 4242, uint32 1500, 'EduWISP — l\\'ora')\n")
	if !ok || pid != 4242 || ms != 1500 || titolo != "EduWISP — l'ora" {
		t.Errorf("estensione: %d %d %q %v", pid, ms, titolo, ok)
	}
	if _, _, _, ok := leggiStatoEstensione("Error: GDBus.Error:org.freedesktop.DBus.Error.UnknownObject"); ok {
		t.Error("un errore non è una risposta")
	}
}

func TestNomiDalMenu(t *testing.T) {
	dir := t.TempDir()
	scrivi := func(nome, testo string) {
		if err := os.WriteFile(filepath.Join(dir, nome), []byte(testo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scrivi("calc.desktop", "[Desktop Entry]\nName=Calculator\nName[it]=Calcolatrice\nExec=gnome-calculator\n[Desktop Action nuova]\nName=Altro\n")
	scrivi("steam.desktop", "[Desktop Entry]\nName=Steam\nExec=env STEAM_X=1 /usr/games/steam %U\n")
	scrivi("app.desktop", "[Desktop Entry]\nName=App\nExec=/usr/bin/flatpak run org.app\n")
	m := leggiMenu([]string{dir})
	if m["gnome-calculator"] != "Calcolatrice" || m["steam"] != "Steam" || len(m) != 2 {
		t.Errorf("menu: %v", m)
	}
}
