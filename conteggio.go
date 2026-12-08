// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Configurazione del collegamento: leggibile solo da SYSTEM (contiene il token).
type Configurazione struct {
	Server   string `json:"server"`
	Token    string `json:"token"`
	Figlio   string `json:"figlio"`
	Telefono string `json:"telefono"`
}

// Stato persistente del servizio: uso di oggi, programmi visti, ultime regole.
type Stato struct {
	Giorno     string            `json:"giorno"`
	Uso        map[string]int64  `json:"uso"`
	Nomi       map[string]string `json:"nomi"`
	AppInviate int               `json:"app_inviate"`
	Regole     Regole            `json:"regole"`
	// Ultimo spegnimento chiesto dal genitore e già fatto (il suo spegni_alle).
	SpentoPer string `json:"spento_per"`
	mu        sync.Mutex
}

func caricaJSON(percorso string, v any) error {
	b, err := os.ReadFile(percorso)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// salvaJSON scrive in modo atomico: un file a metà non si legge mai.
func salvaJSON(percorso string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := percorso + ".nuovo"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, percorso)
}

func NuovoStato() *Stato { return &Stato{Uso: map[string]int64{}, Nomi: map[string]string{}} }

// Conta aggiunge secondi al programma p (giorno nuovo: si riparte da zero).
func (s *Stato) Conta(p, nome string, secondi int64, adesso time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nuovoGiorno(adesso)
	if p == "" {
		return
	}
	s.Uso[p] += secondi
	// Il nome può migliorare (per esempio dopo aver letto il menu delle applicazioni).
	if nome != "" {
		s.Nomi[p] = nome
	}
}

func (s *Stato) nuovoGiorno(adesso time.Time) {
	oggi := adesso.Format("2006-01-02")
	if s.Giorno != oggi {
		s.Giorno = oggi
		s.Uso = map[string]int64{}
	}
	if s.Uso == nil {
		s.Uso = map[string]int64{}
	}
	if s.Nomi == nil {
		s.Nomi = map[string]string{}
	}
}

// Fotografia: copia dell'uso di oggi e delle regole valide oggi, per decidere senza blocchi.
// NomiNoti: copia dei nomi leggibili dei programmi visti su questo PC.
func (s *Stato) NomiNoti() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := make(map[string]string, len(s.Nomi))
	for k, v := range s.Nomi {
		n[k] = v
	}
	return n
}

func (s *Stato) Fotografia(adesso time.Time) (map[string]int64, Regole) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nuovoGiorno(adesso)
	uso := make(map[string]int64, len(s.Uso))
	for k, v := range s.Uso {
		uso[k] = v
	}
	return uso, s.Regole.Per(s.Giorno)
}

func (s *Stato) Aggiorna(r Regole) {
	s.mu.Lock()
	s.Regole = r
	s.mu.Unlock()
}

// DaInviare: uso di oggi (senza i programmi essenziali) ed elenco dei programmi, se è cambiato.
func (s *Stato) DaInviare() ([]UsoApp, []AppNota) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uso := []UsoApp{}
	for p, sec := range s.Uso {
		if !Nascosto(p) {
			uso = append(uso, UsoApp{p, s.Nomi[p], sec})
		}
	}
	sort.Slice(uso, func(i, j int) bool { return uso[i].Pacchetto < uso[j].Pacchetto })
	var app []AppNota
	if len(s.Nomi) != s.AppInviate {
		app = []AppNota{}
		for p, n := range s.Nomi {
			if !Nascosto(p) {
				app = append(app, AppNota{p, n})
			}
		}
		sort.Slice(app, func(i, j int) bool { return app[i].Pacchetto < app[j].Pacchetto })
	}
	return uso, app
}

// TogliSistema toglie dallo stato salvato i componenti di Windows contati dalle versioni
// precedenti: l'elenco cambia, quindi al prossimo invio il server riceve quello pulito.
func (s *Stato) TogliSistema() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.Nomi {
		if Nascosto(p) {
			delete(s.Nomi, p)
			delete(s.Uso, p)
		}
	}
	for p := range s.Uso {
		if Nascosto(p) {
			delete(s.Uso, p)
		}
	}
}

// AggiornaNomi rilegge i nomi dei programmi già visti (per esempio dal menu delle applicazioni).
func (s *Stato) AggiornaNomi(nome func(string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.Nomi {
		if n := nome(p); n != "" {
			s.Nomi[p] = n
		}
	}
}

// Spegni: spegni_alle delle regole attuali e ultimo spegnimento già fatto.
func (s *Stato) Spegni() (alle, fatto string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Regole.SpegniAlle, s.SpentoPer
}

func (s *Stato) SegnaSpento(alle string) {
	s.mu.Lock()
	s.SpentoPer = alle
	s.mu.Unlock()
}

func (s *Stato) AppConfermate(n int) {
	s.mu.Lock()
	s.AppInviate = n
	s.mu.Unlock()
}

func (s *Stato) Salva(percorso string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return salvaJSON(percorso, s)
}

// nomeDiSistema: il nome del programma come lo mostra il sistema (su Linux, dal menu delle
// applicazioni); nil o "" se non lo sa.
var nomeDiSistema func(p string) string

// NomeLeggibile: «Chrome» da «chrome.exe», in mancanza della descrizione del file.
func NomeLeggibile(p string) string {
	if nomeDiSistema != nil {
		if n := nomeDiSistema(p); n != "" {
			return n
		}
	}
	n := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	if n == "" {
		return p
	}
	return strings.ToUpper(n[:1]) + n[1:]
}
