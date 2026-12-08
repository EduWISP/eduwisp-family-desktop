// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"os"
	"testing"
	"time"
)

// Anteprima della finestra con dati di esempio: EDUWISP_ANTEPRIMA=1 go test -run Anteprima
func TestAnteprimaFinestra(t *testing.T) {
	if os.Getenv("EDUWISP_ANTEPRIMA") == "" {
		t.Skip("solo a mano")
	}
	lim := 120
	r := Regole{Figlio: "Test", LimiteGiornaliero: &lim, TempoExtraOggi: 15,
		AppBloccate: []string{"steam.exe"}, LimitiApp: map[string]int{"minecraft.exe": 60},
		NotteDalle: "21:30", NotteFino: "07:00"}
	uso := map[string]int64{"minecraft.exe": 48 * 60, "chrome.exe": 35 * 60, "winword.exe": 22 * 60, "steam.exe": 0}
	nomi := map[string]string{"minecraft.exe": "Minecraft", "chrome.exe": "Google Chrome", "winword.exe": "Microsoft Word", "steam.exe": "Steam"}
	f, _ := NuovaFinestra(anteprima{FaiRiepilogo(uso, nomi, r, time.Now())})
	url, _ := f.Avvia()
	os.WriteFile(os.Getenv("EDUWISP_ANTEPRIMA"), []byte(url), 0o600)
	time.Sleep(40 * time.Second)
}

type anteprima struct{ r Riepilogo }

func (a anteprima) Riepilogo() (Riepilogo, error)    { return a.r, nil }
func (a anteprima) Chiedi(Richiesta) (string, error) { return "Richiesta inviata al genitore.", nil }
