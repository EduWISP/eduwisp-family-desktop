// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build darwin

package main

// L'agente nella sessione del figlio su macOS: legge l'app in primo piano (lsappinfo) e da quanto
// tastiera e mouse sono fermi (ioreg), mostra l'icona nella barra dei menu e la finestra di
// EduWISP. Icona e finestra sono piccoli programmi JavaScript per Automazione (JXA, osascript),
// che fa parte di macOS: niente da installare e nessun permesso speciale.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

//go:embed risorse/mac/icona.js
var scriptIcona []byte

//go:embed risorse/mac/finestra.js
var scriptFinestra []byte

//go:embed risorse/icona-32.png
var immagineIcona []byte

var (
	muInattivo  sync.Mutex
	inattivoSec uint32
	inattivoAl  time.Time

	// finestraAperta: il processo della finestra di EduWISP aperta dall'agente.
	finestraAperta atomic.Uint32
)

// PrimoPiano: il processo dell'app in primo piano (0 se non si sa).
func PrimoPiano() uint32 {
	asn, err := exec.Command("/usr/bin/lsappinfo", "front").Output()
	if err != nil || strings.TrimSpace(string(asn)) == "" {
		senzaVista.Store(true)
		return 0
	}
	out, err := exec.Command("/usr/bin/lsappinfo", "info", "-only", "pid", strings.TrimSpace(string(asn))).Output()
	pid, ok := leggiPid(string(out))
	senzaVista.Store(err != nil || !ok)
	return pid
}

// SecondiInattivo: da quanto il figlio non tocca tastiera e mouse (letto ogni 5 secondi).
func SecondiInattivo() uint32 {
	muInattivo.Lock()
	defer muInattivo.Unlock()
	if time.Since(inattivoAl) < 5*time.Second {
		return inattivoSec
	}
	inattivoAl = time.Now()
	out, err := exec.Command("/usr/sbin/ioreg", "-c", "IOHIDSystem", "-d", "4", "-r", "-k", "HIDIdleTime").Output()
	if err == nil {
		if s, ok := leggiInattivo(string(out)); ok {
			inattivoSec = s
		}
	}
	return inattivoSec
}

// NostraFinestra: l'app in primo piano è la finestra di EduWISP aperta dall'agente.
func NostraFinestra(pid uint32) bool {
	lanciato := finestraAperta.Load()
	for i := 0; i < 4 && pid > 1 && lanciato != 0; i++ {
		if pid == lanciato {
			return true
		}
		pid = processoPadre(pid)
	}
	return false
}

// cartellaSessione: ~/Library/Caches/org.eduwisp.figlio, solo per questo utente.
func cartellaSessione() string {
	casa, err := os.UserHomeDir()
	if err != nil || casa == "" {
		casa = filepath.Join(os.TempDir(), strconv.Itoa(os.Getuid()))
	}
	return filepath.Join(casa, "Library", "Caches", "org.eduwisp.figlio")
}

// notifica: un avviso nel Centro Notifiche di macOS.
func notifica(titolo, testo string) {
	const script = "on run argv\n\tdisplay notification (item 2 of argv) with title (item 1 of argv)\nend run"
	_ = exec.Command("/usr/bin/osascript", "-e", script, titolo, testo).Run()
}

// apriFinestra apre la finestra di EduWISP (JXA con WebKit); se non parte, Chrome in modalità app
// o il browser predefinito.
func apriFinestra(url, dir string) {
	if pid := finestraAperta.Load(); pid != 0 && syscall.Kill(int(pid), 0) == nil {
		return // già aperta
	}
	cmd := exec.Command("/usr/bin/osascript", "-l", "JavaScript", filepath.Join(dir, "finestra.js"), url)
	if err := cmd.Start(); err != nil {
		log.Printf("finestra non aperta: %v", err)
		_ = exec.Command("/usr/bin/open", url).Run()
		return
	}
	finestraAperta.Store(uint32(cmd.Process.Pid))
	inizio := time.Now()
	err := cmd.Wait()
	finestraAperta.CompareAndSwap(uint32(cmd.Process.Pid), 0)
	if err != nil && time.Since(inizio) < 3*time.Second {
		log.Printf("finestra non aperta: %v", err)
		for _, app := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Chromium"} {
			if exec.Command("/usr/bin/open", "-na", app, "--args", "--app="+url, "--window-size=440,780").Run() == nil {
				return
			}
		}
		_ = exec.Command("/usr/bin/open", url).Run()
	}
}

// scriviFile scrive i file dell'icona e della finestra nella cartella della sessione.
func scriviFile(dir string) {
	for nome, b := range map[string][]byte{"icona.js": scriptIcona, "finestra.js": scriptFinestra, "icona.png": immagineIcona} {
		_ = os.WriteFile(filepath.Join(dir, nome), b, 0o600)
	}
}

// avviaIcona tiene viva l'icona nella barra dei menu: se si chiude, riparte.
func avviaIcona(dir string) {
	for {
		inizio := time.Now()
		cmd := exec.Command("/usr/bin/osascript", "-l", "JavaScript", filepath.Join(dir, "icona.js"), dir)
		if err := cmd.Run(); err != nil {
			log.Printf("icona: %v", err)
		}
		if time.Since(inizio) < 30*time.Second {
			time.Sleep(10 * time.Second) // non insistere se non parte
		} else {
			time.Sleep(2 * time.Second)
		}
	}
}

// AvviaInterfaccia: icona, finestra su richiesta e avvisi, finché l'agente vive.
func AvviaInterfaccia() {
	// Nessun altro processo dello stesso utente può agganciarsi all'agente con un debugger.
	_ = unix.PtraceDenyAttach()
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
	scriviFile(dir)
	go avviaIcona(dir)
	richiesta := filepath.Join(dir, "apri")
	var avvisi Avvisi
	var ultimo time.Time
	for adesso := range time.Tick(time.Second) {
		// L'icona chiede di aprire la finestra creando un file.
		if _, err := os.Stat(richiesta); err == nil {
			_ = os.Remove(richiesta)
			go apriFinestra(url, dir)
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

// eseguibileIniziale: l'inode del programma all'avvio; dopo un aggiornamento il file è un altro.
var eseguibileIniziale = func() uint64 {
	exe, _ := os.Executable()
	if fi, err := os.Stat(exe); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return st.Ino
		}
	}
	return 0
}()

var ultimoControlloUtente, utenteAssenteDal time.Time

// AgenteDaChiudere: dopo un aggiornamento o una disinstallazione l'agente vecchio si chiude
// (launchd o il servizio ne avviano uno nuovo). Si chiude anche quando l'utente è uscito.
func AgenteDaChiudere(iniziale string) bool {
	fi, err := os.Stat(iniziale)
	if err != nil {
		return true
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && eseguibileIniziale != 0 && st.Ino != eseguibileIniziale {
		return true
	}
	if time.Since(ultimoControlloUtente) < 30*time.Second {
		return false
	}
	ultimoControlloUtente = time.Now()
	if sessioneUtenteAperta(uint32(os.Getuid())) {
		utenteAssenteDal = time.Time{}
		return false
	}
	if utenteAssenteDal.IsZero() {
		utenteAssenteDal = time.Now()
	}
	return time.Since(utenteAssenteDal) > time.Minute
}
