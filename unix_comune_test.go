// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux || darwin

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
	// Su macOS il percorso di un socket non supera 104 caratteri: cartella corta in /tmp.
	dir, err := os.MkdirTemp("/tmp", "edu")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	NomeCanale = filepath.Join(dir, "canale.sock")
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
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir()) // Linux
	t.Setenv("HOME", t.TempDir())            // macOS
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
