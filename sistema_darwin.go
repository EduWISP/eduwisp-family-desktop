// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build darwin

package main

// macOS: il servizio gira come root con launchd (LaunchDaemon); l'agente gira nella sessione
// grafica del figlio (LaunchAgent). Una «sessione» qui è l'utente (uid) che sta davanti allo
// schermo, letto dal registro di sistema (ioreg, IOConsoleUsers). Nessun permesso speciale di
// macOS: comandi di base (ioreg, launchctl, osascript, pmset, shutdown).

import (
	"bytes"
	"errors"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	NomeServizio         = "org.eduwisp.figlio"
	NomeEseguibile       = "eduwisp-figlio"
	EstensioneEseguibile = ""
	nessunaSessione      = 0xFFFFFFFF
	etichettaAgente      = "org.eduwisp.figlio.agente"
)

// NomeCanale: il socket del servizio. Tutti possono connettersi, ma il servizio accetta le
// segnalazioni solo dal suo stesso programma (controlla chi c'è dall'altra parte).
var NomeCanale = "/var/run/eduwisp-figlio.sock"

func CartellaDati() string       { return "/Library/Application Support/EduWISP/Figlio" }
func CartellaProgramma() string  { return "/Library/EduWISP/Figlio" }
func FileConfigurazione() string { return filepath.Join(CartellaDati(), "configurazione.json") }
func FileStato() string          { return filepath.Join(CartellaDati(), "stato.json") }

// ----- sessioni (IOConsoleUsers) -----

type sessioneConsole struct {
	uid      uint32
	bloccata bool
	letta    time.Time
}

var (
	muSessione    sync.Mutex
	ultimaLettura sessioneConsole
)

// sessioneAttuale: l'utente davanti allo schermo (letto al massimo una volta al secondo).
func sessioneAttuale() sessioneConsole {
	muSessione.Lock()
	defer muSessione.Unlock()
	if time.Since(ultimaLettura.letta) < time.Second {
		return ultimaLettura
	}
	s := sessioneConsole{uid: nessunaSessione, letta: time.Now()}
	defer func() { ultimaLettura = s }()
	out, err := exec.Command("/usr/sbin/ioreg", "-n", "Root", "-d1").Output()
	if err != nil {
		return s
	}
	uid, bloccata, ok := leggiConsole(string(out))
	// uid 0: la finestra di accesso, nessun utente.
	if ok && uid != 0 {
		s.uid, s.bloccata = uid, bloccata
	}
	return s
}

// SessioneConsole: l'utente davanti allo schermo, o nessunaSessione.
func SessioneConsole() uint32 { return sessioneAttuale().uid }

// SessioneAttiva: quella sessione è davanti allo schermo e non è bloccata.
func SessioneAttiva(uid uint32) bool {
	s := sessioneAttuale()
	return uid != nessunaSessione && s.uid == uid && !s.bloccata
}

// SessioneDi: l'utente (reale) a cui appartiene il processo, secondo il kernel.
func SessioneDi(pid uint32) (uint32, bool) {
	if pid == 0 {
		return 0, false
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", int(pid))
	if err != nil || k.Proc.P_pid != int32(pid) {
		return 0, false
	}
	return k.Eproc.Pcred.P_ruid, true
}

// processoPadre: il processo che ha avviato pid (0 se non si sa).
func processoPadre(pid uint32) uint32 {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", int(pid))
	if err != nil || k.Proc.P_pid != int32(pid) || k.Eproc.Ppid < 0 {
		return 0
	}
	return uint32(k.Eproc.Ppid)
}

// nomeUtente: il nome breve dell'utente (per i comandi che lo vogliono).
func nomeUtente(uid uint32) (string, error) {
	out, err := exec.Command("/usr/bin/id", "-un", strconv.FormatUint(uint64(uid), 10)).Output()
	if err != nil {
		return "", err
	}
	nome := strings.TrimSpace(string(out))
	if nome == "" {
		return "", errors.New("utente sconosciuto")
	}
	return nome, nil
}

// AmministratoreNellaSessione: l'utente è amministratore del Mac (gruppo admin).
func AmministratoreNellaSessione(uid uint32) (bool, error) {
	if uid == 0 {
		return true, nil
	}
	nome, err := nomeUtente(uid)
	if err != nil {
		return false, err
	}
	out, _ := exec.Command("/usr/sbin/dseditgroup", "-o", "checkmember", "-m", nome, "admin").Output()
	return strings.HasPrefix(strings.TrimSpace(string(out)), "yes"), nil
}

// ----- processi -----

// argomentiProcesso legge dal kernel (kern.procargs2) il programma eseguito e i suoi argomenti.
// Per i processi di altri utenti serve root (il servizio).
func argomentiProcesso(pid uint32) (exe string, argomenti []string, err error) {
	b, err := unix.SysctlRaw("kern.procargs2", int(pid))
	if err != nil {
		return "", nil, err
	}
	return leggiProcargs(b)
}

// PercorsoDi: l'eseguibile del processo (per un'app, quello dentro Nome.app/Contents/MacOS).
func PercorsoDi(pid uint32) (string, error) {
	if pid == 0 {
		return "", errors.New("nessun processo")
	}
	exe, _, err := argomentiProcesso(pid)
	if err != nil {
		return "", err
	}
	return exe, nil
}

// DiSistemaQui: componente di macOS da non contare e non chiudere mai (Finder, Dock, finestra di
// accesso, servizi in /System/Library e /usr). Le app in /System/Applications (Calcolatrice,
// Terminale, Scacchi…) invece si regolano come le altre.
func DiSistemaQui(percorso string) bool {
	if Nascosto(Programma(percorso)) {
		return true
	}
	for _, c := range []string{"/System/Library/", "/usr/libexec/", "/usr/sbin/", "/usr/bin/", "/sbin/", "/bin/", "/Library/Apple/", "/System/iOSSupport/"} {
		if strings.HasPrefix(percorso, c) {
			return true
		}
	}
	return false
}

// AgenteAttivo: c'è già un agente di questo programma che gira come quell'utente.
func AgenteAttivo(uid uint32) bool {
	mio, _ := os.Executable()
	tutti, err := unix.SysctlKinfoProcSlice("kern.proc.uid", int(uid))
	if err != nil {
		return false
	}
	for _, k := range tutti {
		if k.Eproc.Pcred.P_ruid != uid {
			continue
		}
		exe, arg, err := argomentiProcesso(uint32(k.Proc.P_pid))
		if err == nil && exe == mio && len(arg) > 1 && arg[1] == "agente" {
			return true
		}
	}
	return false
}

// sessioneUtenteAperta: l'utente ha ancora una sessione grafica (la sua «loginwindow»).
func sessioneUtenteAperta(uid uint32) bool {
	tutti, err := unix.SysctlKinfoProcSlice("kern.proc.uid", int(uid))
	if err != nil {
		return true // nel dubbio sì
	}
	for _, k := range tutti {
		if nome := string(bytes.TrimRight(k.Proc.P_comm[:], "\x00")); nome == "loginwindow" {
			return true
		}
	}
	return false
}

// ----- comandi nella sessione del figlio -----

// comandoUtente prepara un comando che gira come l'utente, nella sua sessione grafica
// (launchctl asuser entra nella sessione, sudo -u cambia utente).
func comandoUtente(uid uint32, nome string, argomenti ...string) (*exec.Cmd, error) {
	if uid == 0 || uid == nessunaSessione {
		return nil, errors.New("nessun utente")
	}
	u := strconv.FormatUint(uint64(uid), 10)
	arg := append([]string{"asuser", u, "/usr/bin/sudo", "-n", "-u", "#" + u, "--", nome}, argomenti...)
	cmd := exec.Command("/bin/launchctl", arg...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, nil
}

// AvviaNellaSessione avvia l'agente nella sessione dell'utente. Di solito lo avvia già launchd
// all'accesso (LaunchAgent): qui gli si chiede di (ri)avviarlo.
func AvviaNellaSessione(uid uint32, exe, argomenti string) error {
	if uid == 0 {
		return errors.New("niente agente per root")
	}
	servizio := "gui/" + strconv.FormatUint(uint64(uid), 10) + "/" + etichettaAgente
	if err := exec.Command("/bin/launchctl", "kickstart", servizio).Run(); err == nil {
		return nil
	}
	// LaunchAgent non caricato in questa sessione (installato dopo l'accesso): si carica ora.
	dominio := "gui/" + strconv.FormatUint(uint64(uid), 10)
	if err := exec.Command("/bin/launchctl", "bootstrap", dominio, fileAgente).Run(); err == nil {
		return nil
	}
	cmd, err := comandoUtente(uid, exe, strings.Fields(argomenti)...)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// dialogo: AppleScript per i messaggi; i testi arrivano come argomenti (niente da «scappare»).
const dialogo = `on run argv
	set titolo to item 1 of argv
	set testo to item 2 of argv
	set attesa to (item 3 of argv) as integer
	activate
	if item 4 of argv is "domanda" then
		set r to display dialog testo with title titolo buttons {"No", "Sì"} default button "Sì" giving up after attesa
	else
		set r to display dialog testo with title titolo buttons {"OK"} default button "OK" giving up after attesa
	end if
	if gave up of r then return "no"
	if button returned of r is "Sì" then return "si"
	return "ok"
end run`

// Messaggio mostra una finestra a chi usa il Mac; con domanda, true se risponde «Sì».
func Messaggio(uid uint32, titolo, testo string, domanda bool, secondi uint32) bool {
	tipo := "info"
	if domanda {
		tipo = "domanda"
	}
	cmd, err := comandoUtente(uid, "/usr/bin/osascript", "-e", dialogo, titolo, testo, strconv.FormatUint(uint64(secondi), 10), tipo)
	if err != nil {
		log.Printf("messaggio non mostrato: %v", err)
		return false
	}
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "si"
}

// BloccaSessione spegne lo schermo: con «Richiedi password subito» (Impostazioni → Schermata
// bloccata) si torna alla richiesta della password.
func BloccaSessione(uid uint32) {
	if cmd, err := comandoUtente(uid, "/usr/bin/pmset", "displaysleepnow"); err == nil {
		_ = cmd.Run()
	}
}

// SpegniComputer: spegnimento chiesto dal genitore, dopo il preavviso.
func SpegniComputer() error { return exec.Command("/sbin/shutdown", "-h", "now").Run() }

// ----- canale tra agente e servizio (socket Unix) -----

// pidDelCliente: chi c'è dall'altra parte del socket, secondo il kernel (non falsificabile).
func pidDelCliente(c net.Conn) uint32 {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0
	}
	var pid uint32
	_ = raw.Control(func(fd uintptr) {
		if v, err := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID); err == nil && v > 0 {
			pid = uint32(v)
		}
	})
	return pid
}

// File installati fuori dalle cartelle del programma e dei dati.
const (
	fileDemone          = "/Library/LaunchDaemons/org.eduwisp.figlio.plist"
	fileAgente          = "/Library/LaunchAgents/org.eduwisp.figlio.agente.plist"
	collegamentoComando = "/usr/local/bin/eduwisp-figlio"
)

// TogliInstallazione: disinstallazione consentita dal genitore. Toglie tutto, poi launchd
// ferma il servizio (bootout) e non lo riavvia più.
func TogliInstallazione() {
	if tutti, err := unix.SysctlKinfoProcSlice("kern.proc.all"); err == nil {
		visti := map[uint32]bool{}
		for _, k := range tutti {
			if uid := k.Eproc.Pcred.P_ruid; uid != 0 && !visti[uid] {
				visti[uid] = true
				_ = exec.Command("/bin/launchctl", "bootout", "gui/"+strconv.FormatUint(uint64(uid), 10)+"/"+etichettaAgente).Run()
			}
		}
	}
	for _, f := range []string{fileAgente, fileDemone, collegamentoComando} {
		_ = os.Remove(f)
	}
	_ = os.RemoveAll(CartellaDati())
	_ = os.RemoveAll(CartellaProgramma())
	log.Printf("disinstallato")
	_ = exec.Command("/bin/launchctl", "bootout", "system/"+NomeServizio).Run()
	os.Exit(0)
}
