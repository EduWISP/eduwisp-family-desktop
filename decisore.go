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
	// Linux (GNOME): questo programma, la barra in alto e le impostazioni, i file, i messaggi.
	"eduwisp-figlio": true, "gnome-shell": true, "nautilus": true, "gnome-control-center": true,
	"xdg-desktop-portal-gnome": true, "xdg-desktop-portal-gtk": true, "zenity": true,
	// macOS: Finder, Dock, accesso e blocco, barra dei menu, Impostazioni, messaggi e finestra
	// di EduWISP (osascript).
	"finder": true, "dock": true, "loginwindow": true, "systemuiserver": true, "controlcenter": true,
	"notificationcenter": true, "spotlight": true, "system settings": true, "system preferences": true,
	"osascript": true, "securityagent": true, "coreservicesuiagent": true, "screensaverengine": true,
}

// ProgrammiUtenteDiWindows: stanno nella cartella di Windows ma il genitore li vede e li può
// regolare come gli altri programmi.
var ProgrammiUtenteDiWindows = map[string]bool{
	"cmd.exe": true, "powershell.exe": true, "powershell_ise.exe": true, "notepad.exe": true,
	"mspaint.exe": true, "regedit.exe": true, "write.exe": true,
}

// SistemaNoti: componenti di Windows riconosciuti dal nome, anche dove manca il percorso (stato
// salvato da versioni precedenti). Alcuni sono critici: chiuderli fa ripartire il PC.
var SistemaNoti = map[string]bool{
	"csrss.exe": true, "wwahost.exe": true, "dwm.exe": true, "sihost.exe": true,
	"winlogon.exe": true, "wininit.exe": true, "smss.exe": true, "lsass.exe": true,
	"services.exe": true, "svchost.exe": true, "fontdrvhost.exe": true, "runtimebroker.exe": true,
	"taskhostw.exe": true, "ctfmon.exe": true, "dllhost.exe": true, "rundll32.exe": true,
	"conhost.exe": true, "openwith.exe": true, "pickerhost.exe": true, "taskmgr.exe": true,
	"useroobebroker.exe": true, "securityhealthsystray.exe": true, "smartscreen.exe": true,
	"lockscreencontent.exe": true, "userinit.exe": true, "werfault.exe": true,
	// Linux: sessione grafica e servizi del desktop fuori da /usr/libexec.
	"gnome-session-binary": true, "xorg": true, "xwayland": true, "gdm-x-session": true,
	"gdm-wayland-session": true, "systemd": true, "dbus-daemon": true, "dbus-broker": true,
	"pipewire": true, "wireplumber": true, "pulseaudio": true, "gnome-keyring-daemon": true,
	"ibus-daemon": true, "ibus-x11": true, "update-notifier": true, "snapd-desktop-integration": true,
	"packagekitd": true,
}

// Nascosto: programma che il genitore non vede e non regola (sistema o essenziale).
func Nascosto(p string) bool { return Essenziali[p] || SistemaNoti[p] }

// DiSistema: componente di Windows (nella cartella di sistema), da non contare, non mostrare e
// non chiudere mai. Fanno eccezione pochi programmi d'uso comune (ProgrammiUtenteDiWindows).
func DiSistema(percorso, cartellaWindows string) bool {
	p := Programma(percorso)
	if ProgrammiUtenteDiWindows[p] {
		return false
	}
	if Nascosto(p) {
		return true
	}
	cartella := strings.TrimRight(strings.ToLower(strings.ReplaceAll(cartellaWindows, "/", `\`)), `\`)
	if cartella == "" {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.ReplaceAll(percorso, "/", `\`)), cartella+`\`)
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

// PrimaDelBlocco: fra quanti secondi il programma p, che adesso si può usare, verrà fermato (tempo
// del programma, tempo di oggi o inizio della notte) e perché; ok=false se nessun limite lo ferma.
// Serve al preavviso di 2 minuti, con la stessa logica dell'app Android.
func PrimaDelBlocco(p string, r *Regole, uso map[string]int64, adesso time.Time) (int64, Motivo, bool) {
	if esente(p, r) {
		return 0, Libero, false
	}
	var secondi int64
	motivo := Libero
	prendi := func(s int64, m Motivo) {
		if s > 0 && (motivo == Libero || s < secondi) {
			secondi, motivo = s, m
		}
	}
	usata := usoComplessivo(uso, r)[p]
	extra := r.TempoExtraApp[p]
	var fineExtra int64
	for _, e := range extra {
		if usata < e.fine() && e.fine() > fineExtra {
			fineExtra = e.fine()
		}
	}
	if fineExtra > 0 {
		// Con il tempo extra del programma contano solo la sua fine e la notte.
		prendi(fineExtra-usata, LimiteApp)
	} else {
		if lim, ok := r.LimitiApp[p]; ok {
			tot := lim
			for _, e := range extra {
				tot += e.Minuti
			}
			prendi(int64(tot)*60-usata, LimiteApp)
		}
		if v, ok := restano(r.LimiteGiornaliero, usoTotale(uso, r), r); ok {
			prendi(v, LimiteGiornaliero)
		}
		if v, ok := restano(r.LimiteDispositivo, usoDispositivo(uso, r), r); ok {
			prendi(v, LimiteDispositivo)
		}
	}
	if dalle, ok := orario(r.NotteDalle); ok && !inNotte(r, adesso) {
		if _, ok2 := orario(r.NotteFino); ok2 {
			ora := int64(adesso.Hour()*3600 + adesso.Minute()*60 + adesso.Second())
			s := int64(dalle)*60 - ora
			if s <= 0 {
				s += 86400
			}
			prendi(s, Notte)
		}
	}
	return secondi, motivo, motivo != Libero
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

// AzioneSpegni: cosa fare adesso con lo spegnimento chiesto dal genitore.
type AzioneSpegni int

const (
	SpegniNiente  AzioneSpegni = iota
	SpegniAvvisa               // manca ancora: avvisare chi usa il PC di salvare
	SpegniOra                  // è l'ora
	SpegniScaduto              // il PC era spento all'ora chiesta: non si rispegne all'accensione
)

// RitardoMassimoSpegni: oltre, lo spegnimento chiesto non vale più.
const RitardoMassimoSpegni = 10 * time.Minute

// Spegnimento decide da spegni_alle ([alle]) e dall'ultimo spegnimento già fatto ([fatto]).
func Spegnimento(alle, fatto string, adesso time.Time) (AzioneSpegni, time.Time) {
	if alle == "" || alle == fatto {
		return SpegniNiente, time.Time{}
	}
	t, err := time.Parse(time.RFC3339, alle)
	if err != nil {
		return SpegniNiente, time.Time{}
	}
	switch {
	case !adesso.Before(t.Add(RitardoMassimoSpegni)):
		return SpegniScaduto, t
	case !adesso.Before(t):
		return SpegniOra, t
	}
	return SpegniAvvisa, t
}
