// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

// L'agente nella sessione GNOME del figlio. Chiede all'estensione EduWISP di GNOME Shell quale
// finestra è in primo piano (con Wayland nessun altro programma può saperlo); con X11, se
// l'estensione manca, lo chiede a xprop. Scrive il riepilogo per l'icona dell'estensione, mostra
// gli avvisi come notifiche e apre la finestra di EduWISP quando l'icona lo chiede.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const UUIDEstensione = "figlio@eduwisp.org"

// titoloFinestra: il <title> di risorse/finestra.html.
const titoloFinestra = "EduWISP"

var (
	muDesktop      sync.Mutex
	ultimoInattivo uint32
	ultimoTitolo   string
	finestraAperta atomic.Uint32 // il browser lanciato per la finestra di EduWISP
)

var reGdbus = regexp.MustCompile(`^\(uint32 (\d+), uint32 (\d+), '((?:[^'\\]|\\.)*)'\)$`)

// leggiStatoEstensione interpreta la risposta di gdbus: «(uint32 PID, uint32 MS, 'TITOLO')».
func leggiStatoEstensione(out string) (pid, inattivoMs uint32, titolo string, ok bool) {
	m := reGdbus.FindStringSubmatch(strings.TrimSpace(out))
	if m == nil {
		return 0, 0, "", false
	}
	p, _ := strconv.ParseUint(m[1], 10, 32)
	i, _ := strconv.ParseUint(m[2], 10, 32)
	return uint32(p), uint32(i), strings.ReplaceAll(m[3], `\'`, `'`), true
}

func statoDaEstensione() (uint32, uint32, string, bool) {
	out, err := exec.Command("gdbus", "call", "--session", "--timeout", "2", "--dest", "org.gnome.Shell",
		"--object-path", "/org/eduwisp/Figlio", "--method", "org.eduwisp.Figlio.Stato").Output()
	if err != nil {
		return 0, 0, "", false
	}
	return leggiStatoEstensione(string(out))
}

var reXprop = regexp.MustCompile(`(?:window id # |= )(0x[0-9a-fA-F]+|\d+)`)

// statoDaX11: senza estensione, con X11: la finestra attiva e il suo processo con xprop.
func statoDaX11() (uint32, string, bool) {
	if os.Getenv("DISPLAY") == "" {
		return 0, "", false
	}
	out, err := exec.Command("xprop", "-root", "_NET_ACTIVE_WINDOW").Output()
	if err != nil {
		return 0, "", false
	}
	m := reXprop.FindStringSubmatch(string(out))
	if m == nil || m[1] == "0x0" {
		return 0, "", true
	}
	out, err = exec.Command("xprop", "-id", m[1], "_NET_WM_PID", "_NET_WM_NAME").Output()
	if err != nil {
		return 0, "", false
	}
	var pid uint32
	titolo := ""
	for _, riga := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(riga, " = ")
		switch {
		case strings.HasPrefix(k, "_NET_WM_PID"):
			n, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 32)
			pid = uint32(n)
		case strings.HasPrefix(k, "_NET_WM_NAME"):
			titolo, _ = strconv.Unquote(strings.TrimSpace(v))
		}
	}
	return pid, titolo, true
}

// inattivoDaMutter: millisecondi senza tastiera e mouse, dal monitor di GNOME.
func inattivoDaMutter() uint32 {
	out, err := exec.Command("gdbus", "call", "--session", "--timeout", "2", "--dest", "org.gnome.Mutter.IdleMonitor",
		"--object-path", "/org/gnome/Mutter/IdleMonitor/Core", "--method", "org.gnome.Mutter.IdleMonitor.GetIdletime").Output()
	if err != nil {
		return 0
	}
	s := strings.Trim(strings.TrimSpace(string(out)), "(),")
	n, _ := strconv.ParseUint(strings.TrimPrefix(s, "uint64 "), 10, 64)
	return uint32(min(n, 0xFFFFFFFF))
}

// PrimoPiano: il processo della finestra in primo piano (0 se non si sa).
func PrimoPiano() uint32 {
	pid, inattivo, titolo, ok := statoDaEstensione()
	if !ok {
		var x11 bool
		pid, titolo, x11 = statoDaX11()
		if x11 {
			inattivo = inattivoDaMutter()
		}
		ok = x11
	}
	muDesktop.Lock()
	ultimoInattivo, ultimoTitolo = inattivo, titolo
	muDesktop.Unlock()
	senzaVista.Store(!ok)
	return pid
}

// SecondiInattivo: da quanto il figlio non tocca tastiera e mouse (letto con PrimoPiano).
func SecondiInattivo() uint32 {
	muDesktop.Lock()
	defer muDesktop.Unlock()
	return ultimoInattivo / 1000
}

// senzaVista: l'agente non riesce a sapere cosa è in primo piano (estensione spenta con Wayland).
var senzaVista atomic.Bool

// NostraFinestra: la finestra in primo piano è quella di EduWISP aperta dall'agente.
func NostraFinestra(pid uint32) bool {
	lanciato := finestraAperta.Load()
	if pid == 0 || lanciato == 0 {
		return false
	}
	muDesktop.Lock()
	titolo := ultimoTitolo
	muDesktop.Unlock()
	// Mentre carica, il browser mostra l'indirizzo al posto del titolo della pagina.
	if !strings.HasPrefix(titolo, titoloFinestra) && !strings.HasPrefix(titolo, "127.0.0.1:") {
		return false
	}
	// Il browser può mostrare la finestra in un suo processo figlio.
	for i := 0; i < 6 && pid > 1; i++ {
		if pid == lanciato {
			return true
		}
		pid = processoPadre(pid)
	}
	return false
}

func processoPadre(pid uint32) uint32 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// Il nome tra parentesi può contenere spazi: si legge dopo l'ultima «)».
	s := string(b)
	campi := strings.Fields(s[strings.LastIndex(s, ")")+1:])
	if len(campi) < 2 {
		return 0
	}
	n, _ := strconv.ParseUint(campi[1], 10, 32)
	return uint32(n)
}

// cartellaSessione: $XDG_RUNTIME_DIR/eduwisp-figlio, solo per questo utente.
func cartellaSessione() string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return filepath.Join(base, "eduwisp-figlio")
}

// statoIcona: quello che l'icona dell'estensione mostra nella barra in alto e nel suo menu.
type statoIcona struct {
	Aggiornato int64    `json:"aggiornato"`
	Etichetta  string   `json:"etichetta"`
	Titolo     string   `json:"titolo"`
	Righe      []string `json:"righe"`
	Errore     string   `json:"errore,omitempty"`
}

func faiStatoIcona(rp *Riepilogo, err error, adesso time.Time) statoIcona {
	s := statoIcona{Aggiornato: adesso.Unix(), Righe: []string{}}
	if err != nil || rp == nil {
		s.Etichetta, s.Titolo = "!", "EduWISP"
		s.Errore = "Il servizio EduWISP non risponde."
		return s
	}
	s.Titolo = rigaTempo(rp)
	switch {
	case rp.Stato != Libero:
		s.Etichetta = "⏸"
	case rp.Rimasti != nil:
		s.Etichetta = durataBreve(*rp.Rimasti)
	}
	for _, p := range rp.Programmi {
		if len(s.Righe) == 6 {
			break
		}
		riga := p.Nome + " · " + durataBreve(p.Secondi)
		if p.Stato != Libero {
			riga += " · " + p.StatoTesto
		}
		s.Righe = append(s.Righe, riga)
	}
	return s
}

// notifica: un avviso a comparsa di GNOME, che resta finché il figlio non lo vede.
func notifica(titolo, testo string) {
	icona := filepath.Join(cartellaEstensione, "icona.png")
	_ = exec.Command("notify-send", "--app-name=EduWISP", "--urgency=critical", "--icon="+icona, titolo, testo).Run()
}

// apriFinestra apre la pagina di EduWISP in un browser in modalità app, se c'è, con un profilo suo.
func apriFinestra(url string) {
	if pid := finestraAperta.Load(); pid != 0 && syscall.Kill(int(pid), 0) == nil {
		return // già aperta
	}
	profilo := filepath.Join(os.Getenv("HOME"), ".local", "share", "eduwisp-figlio", "finestra")
	_ = os.MkdirAll(profilo, 0o700)
	var cmd *exec.Cmd
	for _, b := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "brave-browser", "microsoft-edge"} {
		if p, err := exec.LookPath(b); err == nil {
			cmd = exec.Command(p, "--app="+url, "--user-data-dir="+profilo, "--window-size=440,780",
				"--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync",
				"--password-store=basic") // niente portachiavi: con l'accesso automatico chiederebbe una password
			break
		}
	}
	if cmd == nil {
		for _, b := range []string{"firefox", "firefox-esr"} {
			if p, err := exec.LookPath(b); err == nil {
				cmd = exec.Command(p, "--new-instance", "--profile", profilo, url)
				break
			}
		}
	}
	if cmd == nil {
		// Il browser predefinito: la finestra però conta come uso del browser.
		_ = exec.Command("xdg-open", url).Start()
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("finestra non aperta: %v", err)
		return
	}
	finestraAperta.Store(uint32(cmd.Process.Pid))
	go func() {
		_ = cmd.Wait()
		finestraAperta.CompareAndSwap(uint32(cmd.Process.Pid), 0)
	}()
}

// abilitaEstensione: l'icona EduWISP deve restare accesa nella barra in alto.
func abilitaEstensione() {
	if exec.Command("gnome-extensions", "enable", UUIDEstensione).Run() == nil {
		return
	}
	// GNOME non l'ha ancora caricata (serve uscire e rientrare): si mette tra quelle da accendere.
	out, err := exec.Command("gsettings", "get", "org.gnome.shell", "enabled-extensions").Output()
	if err != nil || strings.Contains(string(out), UUIDEstensione) {
		return
	}
	elenco := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "@as"))
	if elenco == "[]" || elenco == "" {
		elenco = "['" + UUIDEstensione + "']"
	} else {
		elenco = strings.TrimSuffix(elenco, "]") + ", '" + UUIDEstensione + "']"
	}
	_ = exec.Command("gsettings", "set", "org.gnome.shell", "enabled-extensions", elenco).Run()
}

// AvviaInterfaccia: finestra, icona dell'estensione, avvisi. Non ritorna.
func AvviaInterfaccia() {
	// Nessun altro processo dello stesso utente può ispezionare o pilotare l'agente.
	_, _, _ = syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0)
	f, err := NuovaFinestra(fonteServizio{})
	if err != nil {
		log.Printf("finestra: %v", err)
		return
	}
	url, err := f.Avvia()
	if err != nil {
		log.Printf("finestra: %v", err)
		return
	}
	dir := cartellaSessione()
	_ = os.MkdirAll(dir, 0o700)
	richiesta := filepath.Join(dir, "apri")
	var avvisi Avvisi
	var ultimo, ultimaEstensione time.Time
	for adesso := range time.Tick(time.Second) {
		// L'icona chiede di aprire la finestra creando un file.
		if _, err := os.Stat(richiesta); err == nil {
			_ = os.Remove(richiesta)
			go apriFinestra(url)
		}
		if AgenteCieco() && adesso.Sub(ultimaEstensione) >= time.Minute {
			ultimaEstensione = adesso
			go abilitaEstensione()
		}
		if adesso.Sub(ultimo) < 5*time.Second {
			continue
		}
		ultimo = adesso
		r, err := parla(Segnalazione{Tipo: "riepilogo"})
		rp := r.Riepilogo
		if err == nil && rp == nil {
			err = fmt.Errorf("riepilogo mancante")
		}
		if b, e := json.Marshal(faiStatoIcona(rp, err, adesso)); e == nil {
			_ = os.WriteFile(filepath.Join(dir, "stato.json.nuovo"), b, 0o600)
			_ = os.Rename(filepath.Join(dir, "stato.json.nuovo"), filepath.Join(dir, "stato.json"))
		}
		if titolo, testo, ok := avvisi.Prossimo(rp, adesso); ok {
			go notifica(titolo, testo)
		}
	}
}

// bloccoAgente resta aperto finché l'agente vive: GNOME all'accesso e il servizio possono
// avviarne uno ciascuno, ma ne resta uno solo.
var bloccoAgente *os.File

// UnicoAgente: true se questo è l'unico agente della sessione.
func UnicoAgente() bool {
	dir := cartellaSessione()
	_ = os.MkdirAll(dir, 0o700)
	f, err := os.OpenFile(filepath.Join(dir, "agente.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return true
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return false
	}
	bloccoAgente = f
	return true
}

// AgenteCieco: l'agente non vede la finestra in primo piano.
func AgenteCieco() bool { return senzaVista.Load() }

// AgenteDaChiudere: dopo un aggiornamento o una disinstallazione l'agente vecchio si chiude
// (il servizio ne avvia uno nuovo).
// Si chiude anche quando l'utente non ha più una sessione aperta (è uscito).
func AgenteDaChiudere(iniziale string) bool {
	attuale, err := os.Readlink("/proc/self/exe")
	if err != nil || attuale != iniziale {
		return true
	}
	if time.Since(ultimoControlloUtente) < 30*time.Second {
		return false
	}
	ultimoControlloUtente = time.Now()
	out, err := exec.Command("loginctl", "show-user", strconv.Itoa(os.Getuid()), "-p", "State").Output()
	stato := proprieta(string(out))["State"]
	if err != nil || stato == "active" || stato == "online" {
		utenteAssenteDal = time.Time{}
		return false
	}
	if utenteAssenteDal.IsZero() {
		utenteAssenteDal = time.Now()
	}
	return time.Since(utenteAssenteDal) > time.Minute
}

var ultimoControlloUtente, utenteAssenteDal time.Time
