// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestStatoDellIcona(t *testing.T) {
	rimasti := int64(4500)
	rp := &Riepilogo{Rimasti: &rimasti, Programmi: []RiepilogoProgramma{{Nome: "Steam", Secondi: 1800}}}
	s := faiStatoIcona(rp, nil, time.Unix(1000, 0))
	if s.Etichetta != "1 h 15 min" || s.Titolo != "Restano 1 h 15 min oggi" || len(s.Righe) != 1 || s.Aggiornato != 1000 {
		t.Errorf("icona: %+v", s)
	}
	if s := faiStatoIcona(nil, errors.New("giù"), time.Now()); s.Etichetta != "!" || s.Errore == "" {
		t.Errorf("servizio giù: %+v", s)
	}
}

func TestAvvisiUnaVoltaSola(t *testing.T) {
	var a Avvisi
	adesso := time.Date(2026, 12, 8, 16, 0, 0, 0, time.Local)
	rimasti := int64(9 * 60)
	rp := &Riepilogo{Rimasti: &rimasti}
	if titolo, _, ok := a.Prossimo(rp, adesso); !ok || titolo != "Restano 10 minuti" {
		t.Fatalf("avviso a 10 minuti: %q %v", titolo, ok)
	}
	if _, _, ok := a.Prossimo(rp, adesso.Add(5*time.Second)); ok {
		t.Error("lo stesso avviso non si ripete")
	}
	rp.Preavviso = &Preavviso{Chiave: "app:steam", Titolo: "Tra 2 minuti Steam si chiude."}
	if titolo, _, ok := a.Prossimo(rp, adesso.Add(10*time.Second)); !ok || titolo != rp.Preavviso.Titolo {
		t.Errorf("preavviso: %q %v", titolo, ok)
	}
	if _, _, ok := a.Prossimo(rp, adesso.Add(20*time.Second)); ok {
		t.Error("il preavviso non si ripete per lo stesso blocco")
	}
}

// Il canale porta una riga e una risposta, e il servizio sa quale processo c'è dall'altra parte.
func TestCanaleConChiEDallAltraParte(t *testing.T) {
	prima := NomeCanale
	NomeCanale = filepath.Join(t.TempDir(), "canale.sock")
	defer func() { NomeCanale = prima }()
	visto := make(chan uint32, 1)
	go AscoltaCanale(func(rw io.ReadWriter, pid uint32) {
		riga, _ := bufio.NewReader(rw).ReadString('\n')
		var m Segnalazione
		_ = json.Unmarshal([]byte(riga), &m)
		visto <- pid
		b, _ := json.Marshal(Risposta{Ok: m.Tipo == "diagnosi", Messaggio: "ciao"})
		_, _ = rw.Write(append(b, '\n'))
	})
	var r Risposta
	var err error
	for i := 0; i < 50; i++ {
		if r, err = parla(Segnalazione{Tipo: "diagnosi"}); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || !r.Ok || r.Messaggio != "ciao" {
		t.Fatalf("risposta: %+v %v", r, err)
	}
	if pid := <-visto; pid != uint32(os.Getpid()) {
		t.Errorf("pid dall'altra parte %d, atteso %d", pid, os.Getpid())
	}
}

// GNOME e il servizio possono avviare un agente ciascuno: ne resta uno solo.
func TestUnSoloAgente(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if !UnicoAgente() {
		t.Fatal("il primo agente deve partire")
	}
	defer bloccoAgente.Close()
	primo := bloccoAgente
	if UnicoAgente() {
		t.Error("il secondo agente deve uscire")
	}
	bloccoAgente = primo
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
