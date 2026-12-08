// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Su Linux il nome di un programma si prende dal menu delle applicazioni (file .desktop):
// «Calcolatrice» invece di «gnome-calculator». Prima il nome in italiano, se c'è.

func init() { nomeDiSistema = nomeDalMenu }

var (
	muMenu    sync.Mutex
	menu      map[string]string
	menuLetto time.Time
)

func nomeDalMenu(p string) string {
	muMenu.Lock()
	defer muMenu.Unlock()
	if menu == nil || time.Since(menuLetto) > 10*time.Minute {
		menu, menuLetto = leggiMenu(cartelleMenu()), time.Now()
	}
	return menu[p]
}

func cartelleMenu() []string {
	c := []string{"/usr/share/applications", "/usr/local/share/applications",
		"/var/lib/flatpak/exports/share/applications", "/var/lib/snapd/desktop/applications"}
	utenti, _ := filepath.Glob("/home/*/.local/share/applications")
	return append(c, utenti...)
}

// leggiMenu: programma (come lo dà Programma) → nome mostrato nel menu.
func leggiMenu(cartelle []string) map[string]string {
	nomi := map[string]string{}
	for _, c := range cartelle {
		file, _ := filepath.Glob(filepath.Join(c, "*.desktop"))
		for _, f := range file {
			if p, nome := voceMenu(f); p != "" && nome != "" {
				if _, c := nomi[p]; !c {
					nomi[p] = nome
				}
			}
		}
	}
	return nomi
}

// voceMenu legge la sezione [Desktop Entry]: il programma lanciato da Exec e il nome.
func voceMenu(file string) (string, string) {
	f, err := os.Open(file)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	var exec, nome, nomeIt string
	sezione := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		riga := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(riga, "[") {
			sezione = riga
			continue
		}
		if sezione != "[Desktop Entry]" {
			continue
		}
		k, v, ok := strings.Cut(riga, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "Exec":
			exec = v
		case "Name":
			nome = strings.TrimSpace(v)
		case "Name[it]":
			nomeIt = strings.TrimSpace(v)
		}
	}
	if nomeIt != "" {
		nome = nomeIt
	}
	return programmaDaExec(exec), nome
}

// programmaDaExec: «env A=1 /usr/bin/gnome-calculator %U» → «gnome-calculator».
func programmaDaExec(exec string) string {
	for _, parte := range strings.Fields(exec) {
		parte = strings.Trim(parte, `"'`)
		if parte == "env" || strings.Contains(parte, "=") && !strings.HasPrefix(parte, "/") {
			continue
		}
		b := filepath.Base(parte)
		// Flatpak, snap e interpreti non dicono quale processo vedremo.
		if b == "flatpak" || b == "snap" || interprete(b) {
			return ""
		}
		return Programma(b)
	}
	return ""
}
