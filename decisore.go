// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"strings"
	"time"
)

// Motivo per cui un programma, o tutto il PC, è bloccato adesso.
type Motivo string

const (
	Libero            Motivo = ""
	Pausa             Motivo = "pausa"
	Notte             Motivo = "notte"
	Bloccata          Motivo = "bloccata"
	LimiteApp         Motivo = "limite_app"
	LimiteGiornaliero Motivo = "limite_giornaliero"
	LimiteDispositivo Motivo = "limite_dispositivo"
	Nuova             Motivo = "nuova"
)

// Tutto: si ferma il PC intero, non un solo programma.
func (m Motivo) Tutto() bool {
	return m == Pausa || m == Notte || m == LimiteGiornaliero || m == LimiteDispositivo
}

// Testo per il figlio, senza dettagli tecnici.
func (m Motivo) Testo() string {
	switch m {
	case Pausa:
		return "Pausa decisa dal genitore."
	case Notte:
		return "È l'ora della notte: il computer riposa."
	case Bloccata:
		return "Questo programma è bloccato dal genitore."
	case LimiteApp:
		return "Il tempo di oggi per questo programma è finito."
	case LimiteGiornaliero:
		return "Il tempo di oggi è finito."
	case LimiteDispositivo:
		return "Il tempo di oggi su questo computer è finito."
	case Nuova:
		return "Programma nuovo: aspetta che il genitore lo approvi."
	}
	return ""
}

// Essenziali: il desktop, la schermata di blocco, il menu Start e questo programma non si bloccano mai.
var Essenziali = map[string]bool{
	"eduwisp-figlio.exe": true, "explorer.exe": true, "lockapp.exe": true, "logonui.exe": true,
	"shellexperiencehost.exe": true, "startmenuexperiencehost.exe": true, "searchhost.exe": true,
	"searchapp.exe": true, "textinputhost.exe": true, "applicationframehost.exe": true,
	"systemsettings.exe": true, "consent.exe": true, "credentialuibroker.exe": true,
	"shellhost.exe": true, "widgets.exe": true, "": true,
}

// Programma: nome dell'eseguibile in minuscolo, per esempio "chrome.exe".
func Programma(percorso string) string {
	p := strings.ReplaceAll(percorso, "/", `\`)
	if i := strings.LastIndex(p, `\`); i >= 0 {
		p = p[i+1:]
	}
	return strings.ToLower(p)
}

func esente(p string, r *Regole) bool { return Essenziali[p] || contiene(r.SempreConsentite, p) }

func inNotte(r *Regole, adesso time.Time) bool {
	dalle, ok1 := orario(r.NotteDalle)
	fino, ok2 := orario(r.NotteFino)
	if !ok1 || !ok2 {
		return false
	}
	ora := adesso.Hour()*60 + adesso.Minute()
	if dalle <= fino {
		return ora >= dalle && ora < fino
	}
	return ora >= dalle || ora < fino
}

// usoComplessivo: oggi su tutti i dispositivi personali, questo più gli altri.
func usoComplessivo(uso map[string]int64, r *Regole) map[string]int64 {
	tutti := map[string]int64{}
	for k, v := range uso {
		tutti[k] += v
	}
	for k, v := range r.UsoAltri {
		tutti[k] += v
	}
	return tutti
}

func coperti(p string, secondi int64, r *Regole) int64 {
	var t int64
	for _, e := range r.TempoExtraApp[p] {
		c := secondi - e.Da
		if c < 0 {
			c = 0
		}
		if m := int64(e.Minuti) * 60; c > m {
			c = m
		}
		t += c
	}
	return t
}

func usoTotale(uso map[string]int64, r *Regole) int64 {
	var t int64
	for p, s := range usoComplessivo(uso, r) {
		if !esente(p, r) {
			t += s - coperti(p, s, r)
		}
	}
	return t
}

func usoDispositivo(uso map[string]int64, r *Regole) int64 {
	tutti := usoComplessivo(uso, r)
	var t int64
	for p, s := range uso {
		if !esente(p, r) {
			if v := s - coperti(p, tutti[p], r); v > 0 {
				t += v
			}
		}
	}
	return t
}

func restano(limite *int, usati int64, r *Regole) (int64, bool) {
	if limite == nil {
		return 0, false
	}
	v := int64(*limite+r.TempoExtraOggi)*60 - usati
	if v < 0 {
		v = 0
	}
	return v, true
}

// Rimanenti: secondi ancora disponibili oggi qui (il limite più stretto); false se non c'è limite.
func Rimanenti(uso map[string]int64, r *Regole) (int64, bool) {
	a, okA := restano(r.LimiteGiornaliero, usoTotale(uso, r), r)
	b, okB := restano(r.LimiteDispositivo, usoDispositivo(uso, r), r)
	switch {
	case okA && okB:
		if b < a {
			return b, true
		}
		return a, true
	case okA:
		return a, true
	case okB:
		return b, true
	}
	return 0, false
}

// Generale: motivo per fermare tutto il PC, indipendentemente dal programma in primo piano.
func Generale(r *Regole, uso map[string]int64, adesso time.Time) Motivo {
	if t, ok := istante(r.PausaFino); ok && adesso.Before(t) {
		return Pausa
	}
	if inNotte(r, adesso) {
		return Notte
	}
	if v, ok := restano(r.LimiteGiornaliero, usoTotale(uso, r), r); ok && v == 0 {
		return LimiteGiornaliero
	}
	if v, ok := restano(r.LimiteDispositivo, usoDispositivo(uso, r), r); ok && v == 0 {
		return LimiteDispositivo
	}
	return Libero
}

// Valuta decide se il programma p si può usare adesso, con la stessa logica dell'app Android.
func Valuta(p string, r *Regole, uso map[string]int64, adesso time.Time) Motivo {
	if esente(p, r) {
		return Libero
	}
	if t, ok := istante(r.PausaFino); ok && adesso.Before(t) {
		return Pausa
	}
	if inNotte(r, adesso) {
		return Notte
	}
	usata := usoComplessivo(uso, r)[p]
	extra := r.TempoExtraApp[p]
	// L'extra per questo programma vale anche a tempo finito o se è bloccato; notte e pausa restano.
	for _, e := range extra {
		if usata < e.fine() {
			return Libero
		}
	}
	if contiene(r.AppBloccate, p) {
		return Bloccata
	}
	if r.AppApprovate != nil && !contiene(*r.AppApprovate, p) {
		return Nuova
	}
	if _, conLimite := r.LimitiApp[p]; r.SoloScelte && !contiene(r.AppScelte, p) && !conLimite {
		return Bloccata
	}
	if lim, ok := r.LimitiApp[p]; ok {
		tot := lim
		for _, e := range extra {
			tot += e.Minuti
		}
		if usata >= int64(tot)*60 {
			return LimiteApp
		}
	}
	return Generale(r, uso, adesso)
}
