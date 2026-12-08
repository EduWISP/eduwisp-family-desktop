// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

// Linux (Ubuntu/Debian con GNOME): il servizio gira come root con systemd; l'agente gira nella
// sessione grafica del figlio. Una «sessione» qui è l'utente (uid) della sessione grafica attiva
// sul posto principale (seat0), letta da systemd-logind. Solo libreria standard e comandi di base
// (loginctl, systemctl, zenity).

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	NomeServizio         = "eduwisp-figlio"
	NomeEseguibile       = "eduwisp-figlio"
	EstensioneEseguibile = ""
	nessunaSessione      = 0xFFFFFFFF
	// Il servizio esce con questo codice dopo la disinstallazione: systemd non lo riavvia.
	codiceDisinstallato = 7
)

// NomeCanale: il socket del servizio. Tutti possono connettersi, ma il servizio accetta le
// segnalazioni solo dal suo stesso programma (controlla chi c'è dall'altra parte).
var NomeCanale = "/run/eduwisp-figlio.sock"

func CartellaDati() string       { return "/var/lib/eduwisp-figlio" }
func CartellaProgramma() string  { return "/usr/lib/eduwisp-figlio" }
func FileConfigurazione() string { return filepath.Join(CartellaDati(), "configurazione.json") }
func FileStato() string          { return filepath.Join(CartellaDati(), "stato.json") }

// ----- sessioni (systemd-logind) -----

type sessioneGrafica struct {
	id       string
	uid      uint32
	attiva   bool
	bloccata bool
	letta    time.Time
}

var (
	muSessione    sync.Mutex
	ultimaLettura sessioneGrafica
)

// proprieta legge le righe «Chiave=valore» di loginctl show-*.
func proprieta(testo string) map[string]string {
	m := map[string]string{}
	for _, riga := range strings.Split(testo, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(riga), "="); ok {
			m[k] = v
		}
	}
	return m
}

// sessioneAttuale: la sessione grafica attiva su seat0 (letta al massimo una volta al secondo).
func sessioneAttuale() sessioneGrafica {
	muSessione.Lock()
	defer muSessione.Unlock()
	if time.Since(ultimaLettura.letta) < time.Second {
		return ultimaLettura
	}
	s := sessioneGrafica{uid: nessunaSessione, letta: time.Now()}
	defer func() { ultimaLettura = s }()
	out, err := exec.Command("loginctl", "show-seat", "seat0", "-p", "ActiveSession").Output()
	if err != nil {
		return s
	}
	id := proprieta(string(out))["ActiveSession"]
	if id == "" {
		return s
	}
	out, err = exec.Command("loginctl", "show-session", id, "-p", "User", "-p", "Active", "-p", "LockedHint", "-p", "Type", "-p", "Class").Output()
	if err != nil {
		return s
	}
	p := proprieta(string(out))
	// Solo le sessioni grafiche di un utente: non la schermata di accesso (greeter) né un terminale.
	if p["Class"] != "user" || (p["Type"] != "x11" && p["Type"] != "wayland") {
		return s
	}
	uid, err := strconv.ParseUint(p["User"], 10, 32)
	if err != nil {
		return s
	}
	s.id, s.uid = id, uint32(uid)
	s.attiva = p["Active"] == "yes"
	s.bloccata = p["LockedHint"] == "yes"
	return s
}

// SessioneConsole: l'utente della sessione grafica attiva, o nessunaSessione.
func SessioneConsole() uint32 { return sessioneAttuale().uid }

// SessioneAttiva: quella sessione è davanti allo schermo e non è bloccata.
func SessioneAttiva(uid uint32) bool {
	s := sessioneAttuale()
	return uid != nessunaSessione && s.uid == uid && s.attiva && !s.bloccata
}

// uidDaStatus legge l'utente reale dal contenuto di /proc/PID/status.
func uidDaStatus(testo string) (uint32, bool) {
	for _, riga := range strings.Split(testo, "\n") {
		if campi := strings.Fields(riga); len(campi) >= 2 && campi[0] == "Uid:" {
			if v, err := strconv.ParseUint(campi[1], 10, 32); err == nil {
				return uint32(v), true
			}
		}
	}
	return 0, false
}

// SessioneDi: l'utente a cui appartiene il processo.
func SessioneDi(pid uint32) (uint32, bool) {
	if pid == 0 {
		return 0, false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, false
	}
	return uidDaStatus(string(b))
}

// AmministratoreNellaSessione: l'utente può diventare root (gruppi sudo, admin o wheel).
func AmministratoreNellaSessione(uid uint32) (bool, error) {
	if uid == 0 {
		return true, nil
	}
	u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		return false, err
	}
	gruppi, err := u.GroupIds()
	if err != nil {
		return false, err
	}
	for _, g := range gruppi {
		if gr, err := user.LookupGroupId(g); err == nil && (gr.Name == "sudo" || gr.Name == "admin" || gr.Name == "wheel") {
			return true, nil
		}
	}
	return false, nil
}

// ----- processi -----

// Interpreti: il programma vero è lo script o il gioco che eseguono, non l'interprete.
func interprete(nome string) bool {
	for _, p := range []string{"python", "perl", "ruby", "node", "java", "mono", "gjs", "wine", "bash", "dash", "sh"} {
		if nome == p || strings.HasPrefix(nome, p) && strings.Trim(nome[len(p):], "0123456789.-") == "" ||
			p == "wine" && strings.HasPrefix(nome, "wine") {
			return true
		}
	}
	return false
}

// Alias: processi che mostrano la finestra per conto di un programma più noto.
var aliasLinux = map[string]string{
	"steamwebhelper":        "steam",
	"gnome-terminal-server": "gnome-terminal",
}

// nomeDaInterprete: per uno script o un gioco con Wine, il nome del processo (comm) o lo script.
func nomeDaInterprete(comm string, argomenti []string) string {
	if comm != "" && !interprete(comm) {
		return comm
	}
	for _, a := range argomenti[min(1, len(argomenti)):] {
		if a != "" && !strings.HasPrefix(a, "-") {
			return filepath.Base(a)
		}
	}
	return comm
}

// PercorsoDi: l'eseguibile del processo; per gli interpreti, lo script o il programma Windows.
func PercorsoDi(pid uint32) (string, error) {
	if pid == 0 {
		return "", errors.New("nessun processo")
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return "", err
	}
	exe = strings.TrimSuffix(exe, " (deleted)")
	base := filepath.Base(exe)
	if interprete(base) {
		comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		cmd, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if n := nomeDaInterprete(strings.TrimSpace(string(comm)), strings.Split(strings.TrimRight(string(cmd), "\x00"), "\x00")); n != "" {
			base = n
		}
	}
	if a, ok := aliasLinux[base]; ok {
		base = a
	}
	return filepath.Join(filepath.Dir(exe), base), nil
}

// DiSistemaQui: componente del sistema da non contare e non chiudere mai.
func DiSistemaQui(percorso string) bool {
	if p := Programma(percorso); Nascosto(p) {
		return true
	}
	for _, c := range []string{"/usr/libexec/", "/usr/lib/systemd/", "/usr/lib/gdm", "/usr/lib/xorg/", "/usr/lib/policykit-1/", "/usr/lib/polkit-1/"} {
		if strings.HasPrefix(percorso, c) {
			// Il terminale di GNOME sta in /usr/libexec ma è un programma come gli altri.
			return Programma(percorso) != "gnome-terminal"
		}
	}
	return false
}

// Termina chiude il processo: prima con garbo (può salvare), dopo 3 secondi per forza.
// Mai un processo di root: le regole valgono per i programmi di chi usa il PC.
func Termina(pid uint32) error {
	if uid, ok := SessioneDi(pid); !ok || uid == 0 {
		return errors.New("processo non chiudibile")
	}
	if err := syscall.Kill(int(pid), syscall.SIGTERM); err != nil {
		return err
	}
	go func() {
		time.Sleep(3 * time.Second)
		_ = syscall.Kill(int(pid), syscall.SIGKILL)
	}()
	return nil
}

// AgenteAttivo: c'è già un agente di questo programma che gira come quell'utente.
func AgenteAttivo(uid uint32) bool {
	mio, _ := os.Executable()
	voci, _ := os.ReadDir("/proc")
	for _, v := range voci {
		pid, err := strconv.ParseUint(v.Name(), 10, 32)
		if err != nil {
			continue
		}
		if u, ok := SessioneDi(uint32(pid)); !ok || u != uid {
			continue
		}
		exe, err := os.Readlink("/proc/" + v.Name() + "/exe")
		if err != nil || exe != mio {
			continue
		}
		if cmd, _ := os.ReadFile("/proc/" + v.Name() + "/cmdline"); strings.Contains(string(cmd), "\x00agente") {
			return true
		}
	}
	return false
}

// ----- avvio di programmi nella sessione del figlio -----

// ambienteGrafico: le variabili per mostrare finestre e notifiche nella sessione dell'utente,
// prese da un suo processo grafico (o, in mancanza, quelle standard di GNOME).
func ambienteGrafico(uid uint32) ([]string, *user.User, error) {
	u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		return nil, nil, err
	}
	run := fmt.Sprintf("/run/user/%d", uid)
	valori := map[string]string{
		"HOME": u.HomeDir, "USER": u.Username, "LOGNAME": u.Username,
		"PATH": "/usr/local/bin:/usr/bin:/bin", "XDG_RUNTIME_DIR": run,
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=" + run + "/bus",
	}
	voci, _ := os.ReadDir("/proc")
	for _, v := range voci {
		pid, err := strconv.ParseUint(v.Name(), 10, 32)
		if err != nil {
			continue
		}
		if u, ok := SessioneDi(uint32(pid)); !ok || u != uid {
			continue
		}
		b, err := os.ReadFile("/proc/" + v.Name() + "/environ")
		if err != nil || (!strings.Contains(string(b), "\x00DISPLAY=") && !strings.Contains(string(b), "\x00WAYLAND_DISPLAY=")) {
			continue
		}
		for _, kv := range strings.Split(string(b), "\x00") {
			k, val, _ := strings.Cut(kv, "=")
			switch k {
			case "DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS", "LANG", "LANGUAGE", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP":
				valori[k] = val
			}
		}
		break
	}
	if valori["DISPLAY"] == "" && valori["WAYLAND_DISPLAY"] == "" {
		if _, err := os.Stat(run + "/wayland-0"); err == nil {
			valori["WAYLAND_DISPLAY"] = "wayland-0"
		}
		valori["DISPLAY"] = ":0"
	}
	var env []string
	for k, v := range valori {
		env = append(env, k+"="+v)
	}
	return env, u, nil
}

// comandoUtente prepara un comando che gira come l'utente, nella sua sessione grafica.
func comandoUtente(uid uint32, nome string, argomenti ...string) (*exec.Cmd, error) {
	env, u, err := ambienteGrafico(uid)
	if err != nil {
		return nil, err
	}
	gid, _ := strconv.ParseUint(u.Gid, 10, 32)
	var gruppi []uint32
	if ids, err := u.GroupIds(); err == nil {
		for _, g := range ids {
			if v, err := strconv.ParseUint(g, 10, 32); err == nil {
				gruppi = append(gruppi, uint32(v))
			}
		}
	}
	cmd := exec.Command(nome, argomenti...)
	cmd.Env, cmd.Dir = env, u.HomeDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: &syscall.Credential{Uid: uid, Gid: uint32(gid), Groups: gruppi}}
	return cmd, nil
}

// AvviaNellaSessione avvia l'agente come l'utente. Di solito lo avvia già GNOME all'accesso
// (/etc/xdg/autostart): questo serve se manca o è stato chiuso.
func AvviaNellaSessione(uid uint32, exe, argomenti string) error {
	if uid == 0 {
		return errors.New("niente agente per root")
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

// Messaggio mostra una finestra a chi usa il PC (zenity); con domanda, true se risponde «Sì».
func Messaggio(uid uint32, titolo, testo string, domanda bool, secondi uint32) bool {
	tipo := []string{"--info", "--ok-label=OK"}
	if domanda {
		tipo = []string{"--question", "--ok-label=Sì", "--cancel-label=No"}
	}
	// Solo opzioni che esistono sia in zenity 3 (Debian 12, Ubuntu 22.04) sia in zenity 4.
	arg := append(tipo, "--title="+titolo, "--text="+testo, "--width=420", "--timeout="+strconv.FormatUint(uint64(secondi), 10))
	cmd, err := comandoUtente(uid, "zenity", arg...)
	if err != nil {
		log.Printf("messaggio non mostrato: %v", err)
		return false
	}
	return cmd.Run() == nil
}

// BloccaSessione torna alla schermata di blocco.
func BloccaSessione(uid uint32) {
	if s := sessioneAttuale(); s.uid == uid && s.id != "" {
		_ = exec.Command("loginctl", "lock-session", s.id).Run()
	}
}

// SpegniComputer: spegnimento chiesto dal genitore, dopo il preavviso.
func SpegniComputer() error { return exec.Command("systemctl", "poweroff", "-i").Run() }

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
		if cr, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED); err == nil {
			pid = uint32(cr.Pid)
		}
	})
	return pid
}

// AscoltaCanale riceve le segnalazioni; [gestisci] riceve la connessione e il processo che l'ha aperta.
func AscoltaCanale(gestisci func(rw io.ReadWriter, pid uint32)) {
	_ = os.Remove(NomeCanale)
	l, err := net.Listen("unix", NomeCanale)
	if err != nil {
		log.Printf("canale: %v", err)
		return
	}
	// Chiunque può connettersi (l'agente gira come il figlio); il servizio poi controlla chi è.
	_ = os.Chmod(NomeCanale, 0o666)
	for {
		c, err := l.Accept()
		if err != nil {
			log.Printf("canale: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go func() {
			defer c.Close()
			// La verifica di un aggiornamento scaricato a mano può chiedere qualche decina di secondi.
			_ = c.SetDeadline(time.Now().Add(3 * time.Minute))
			gestisci(c, pidDelCliente(c))
		}()
	}
}

// ApriCanale: il lato dell'agente (o di un comando) per parlare con il servizio.
func ApriCanale() (io.ReadWriteCloser, error) { return net.Dial("unix", NomeCanale) }

// ----- servizio systemd -----

// AvviaServizio esegue il ciclo finché systemd non chiede di fermarsi.
func AvviaServizio(nome string, ciclo func(fermati <-chan struct{})) error {
	segnali := make(chan os.Signal, 1)
	signal.Notify(segnali, syscall.SIGTERM, syscall.SIGINT)
	fermati := make(chan struct{})
	go func() {
		<-segnali
		close(fermati)
	}()
	ciclo(fermati)
	return nil
}

// File installati fuori dalle cartelle del programma e dei dati.
const (
	fileUnita           = "/etc/systemd/system/eduwisp-figlio.service"
	fileAvvioSessione   = "/etc/xdg/autostart/eduwisp-figlio.desktop"
	cartellaEstensione  = "/usr/share/gnome-shell/extensions/" + UUIDEstensione
	collegamentoComando = "/usr/local/bin/eduwisp-figlio"
)

// TogliInstallazione: disinstallazione consentita dal genitore. Toglie tutto, poi il servizio
// esce con un codice che systemd non riavvia.
func TogliInstallazione() {
	_ = exec.Command("systemctl", "disable", NomeServizio+".service").Run()
	for _, f := range []string{fileUnita, fileAvvioSessione, collegamentoComando} {
		_ = os.Remove(f)
	}
	_ = os.RemoveAll(cartellaEstensione)
	_ = os.RemoveAll(CartellaDati())
	_ = os.RemoveAll(CartellaProgramma())
	_ = exec.Command("systemctl", "daemon-reload").Run()
	log.Printf("disinstallato")
	os.Exit(codiceDisinstallato)
}
