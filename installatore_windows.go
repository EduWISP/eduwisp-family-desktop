// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Installatore con finestra: doppio clic su eduwisp-figlio.exe. La finestra (Edge in modalità app,
// servita solo su 127.0.0.1 con un token) gira senza privilegi; la conferma da amministratore
// (UAC) arriva solo quando si installa o si disinstalla, eseguendo questo stesso programma con
// il comando a riga di comando e «--esito FILE» per leggerne il risultato.

//go:embed risorse/installa.html
var paginaInstalla []byte

var (
	pShellExecuteExW        = shell32.NewProc("ShellExecuteExW")
	pWaitForSingleObject    = kernel32.NewProc("WaitForSingleObject")
	pGetConsoleWindow       = kernel32.NewProc("GetConsoleWindow")
	pGetConsoleProcessList  = kernel32.NewProc("GetConsoleProcessList")
	pGetExitCodeProcess     = kernel32.NewProc("GetExitCodeProcess")
	erroreAnnullatoDaUtente = syscall.Errno(1223)
)

const ServerPredefinito = "https://family.eduwisp.org"

type shellExecuteInfo struct {
	CbSize    uint32
	Mask      uint32
	Wnd       uintptr
	Verbo     *uint16
	File      *uint16
	Parametri *uint16
	Cartella  *uint16
	Mostra    int32
	InstApp   uintptr
	IDList    uintptr
	Classe    *uint16
	ChiaveCl  uintptr
	Tasto     uint32
	IconaOMon uintptr
	Processo  syscall.Handle
}

// Esito: quello che il comando eseguito come amministratore scrive in «--esito FILE».
type Esito struct {
	Ok        bool   `json:"ok"`
	Messaggio string `json:"messaggio"`
}

// ScriviEsito: usato da main quando c'è «--esito FILE».
func ScriviEsito(file string, messaggio string, err error) {
	e := Esito{Ok: err == nil, Messaggio: messaggio}
	if err != nil {
		e.Messaggio = err.Error()
	}
	b, _ := json.Marshal(e)
	_ = os.WriteFile(file, b, 0o600)
}

// comeAmministratore esegue questo programma con [argomenti] dopo la conferma UAC e ne legge l'esito.
func comeAmministratore(argomenti ...string) Esito {
	exe, err := os.Executable()
	if err != nil {
		return Esito{Messaggio: err.Error()}
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	file := filepath.Join(os.TempDir(), "eduwisp-esito-"+hex.EncodeToString(b)+".json")
	defer os.Remove(file)
	var parti []string
	for _, a := range append(argomenti, "--esito", file) {
		parti = append(parti, syscall.EscapeArg(a))
	}
	info := shellExecuteInfo{
		Mask:      0x40 | 0x100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		Verbo:     utf16("runas"),
		File:      utf16(exe),
		Parametri: utf16(strings.Join(parti, " ")),
		Mostra:    0, // SW_HIDE: niente finestra nera
	}
	info.CbSize = uint32(unsafe.Sizeof(info))
	if r, _, e := pShellExecuteExW.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if errors.Is(e, erroreAnnullatoDaUtente) {
			return Esito{Messaggio: "Serve la conferma da amministratore: riprova e scegli «Sì»."}
		}
		return Esito{Messaggio: "Non riesco ad avviare l'installazione: " + e.Error()}
	}
	defer syscall.CloseHandle(info.Processo)
	pWaitForSingleObject.Call(uintptr(info.Processo), 0xFFFFFFFF)
	var esito Esito
	dati, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(dati, &esito) != nil {
		var codice uint32
		pGetExitCodeProcess.Call(uintptr(info.Processo), uintptr(unsafe.Pointer(&codice)))
		return Esito{Messaggio: "L'operazione si è interrotta senza dire perché (codice " + strconv.FormatUint(uint64(codice), 10) + ")."}
	}
	return esito
}

// statoDelServizio: «RUNNING», «STOPPED»… come lo dice sc.exe, o vuoto.
func statoDelServizio() string {
	out, _ := exec.Command("sc.exe", "query", NomeServizio).CombinedOutput()
	for _, riga := range strings.Split(string(out), "\n") {
		if i := strings.Index(riga, ":"); i > 0 && strings.Contains(riga, "STATE") || strings.Contains(riga, "STATO") {
			campi := strings.Fields(riga[i+1:])
			if len(campi) >= 2 {
				return campi[1]
			}
		}
	}
	return ""
}

// diagnosiServizio: quello che serve per capire da una foto se il servizio lavora.
func diagnosiServizio() map[string]any {
	d := map[string]any{"servizio": statoDelServizio()}
	r, err := parla(Segnalazione{Tipo: "diagnosi"})
	switch {
	case err != nil:
		d["errore"] = err.Error()
	case r.Diagnosi == nil:
		d["errore"] = "il servizio non conosce la diagnosi (versione vecchia)"
	default:
		d["diagnosi"] = r.Diagnosi
	}
	return d
}

// Installato: il servizio EduWISP c'è su questo computer.
func Installato() bool { return esegui("sc.exe", "query", NomeServizio) == nil }

type installatore struct {
	token string
	vivo  atomic.Int64 // ultimo segno di vita della pagina (Unix nanosecondi)
}

func (in *installatore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parti := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parti) != 2 || subtle.ConstantTimeCompare([]byte(parti[0]), []byte(in.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "", http.StatusUnsupportedMediaType)
		return
	}
	switch {
	case parti[1] == "" && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self'; connect-src 'self'")
		_, _ = w.Write(paginaInstalla)
	case parti[1] == "icona.png" && r.Method == http.MethodGet:
		h.Set("Content-Type", "image/png")
		_, _ = w.Write(iconaPNG64)
	case parti[1] == "vivo" && r.Method == http.MethodGet:
		in.vivo.Store(time.Now().UnixNano())
		w.WriteHeader(http.StatusNoContent)
	case parti[1] == "diagnosi" && r.Method == http.MethodGet:
		rispondi(w, http.StatusOK, diagnosiServizio())
	case parti[1] == "stato" && r.Method == http.MethodGet:
		rispondi(w, http.StatusOK, map[string]any{"installato": Installato(), "versione": Versione, "server": ServerPredefinito})
	case parti[1] == "installa" && r.Method == http.MethodPost:
		var q struct{ Server, Codice string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
			rispondi(w, http.StatusBadRequest, Esito{Messaggio: "Richiesta non valida."})
			return
		}
		q.Server, q.Codice = strings.TrimSpace(q.Server), strings.ToUpper(strings.TrimSpace(q.Codice))
		if err := ServerValido(q.Server); err != nil {
			rispondi(w, http.StatusOK, Esito{Messaggio: err.Error()})
			return
		}
		if q.Codice == "" || len(q.Codice) > 32 {
			rispondi(w, http.StatusOK, Esito{Messaggio: "Scrivi il codice di collegamento dato dall'app EduWISP Genitore."})
			return
		}
		rispondi(w, http.StatusOK, comeAmministratore("installa", q.Server, q.Codice))
	case parti[1] == "aggiorna" && r.Method == http.MethodPost:
		// Non serve essere amministratore: decide il genitore con «Autorizza» (PIN o impronta).
		msg, err := PropostaAggiornamento("")
		if err != nil {
			rispondi(w, http.StatusOK, Esito{Messaggio: err.Error()})
			return
		}
		rispondi(w, http.StatusOK, Esito{Ok: true, Messaggio: msg})
	case parti[1] == "disinstalla" && r.Method == http.MethodPost:
		rispondi(w, http.StatusOK, comeAmministratore("disinstalla"))
	default:
		http.NotFound(w, r)
	}
}

// Installatore: la finestra del doppio clic. Resta aperto finché c'è la finestra.
func Installatore() error {
	// Lanciato da Esplora risorse: la console è solo nostra, si nasconde.
	var pid [4]uint32
	if n, _, _ := pGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pid[0])), 4); n == 1 {
		if w, _, _ := pGetConsoleWindow.Call(); w != 0 {
			pShowWindow.Call(w, 0)
		}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	in := &installatore{token: hex.EncodeToString(b)}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	go func() { _ = http.Serve(l, in) }()
	url := "http://" + l.Addr().String() + "/" + in.token + "/"
	fmt.Println("Finestra di EduWISP:", url)
	cmd, err := ApriFinestraApp(url, "installa", 520, 660)
	if err != nil {
		return err
	}
	if cmd != nil {
		go func() { _ = cmd.Wait() }()
	}
	// Edge spesso passa la finestra a un altro suo processo e chiude quello lanciato: l'installatore
	// resta acceso finché la pagina dà segni di vita (ogni 5 secondi), non finché vive quel processo.
	avvio := time.Now()
	for {
		time.Sleep(2 * time.Second)
		ultimo := in.vivo.Load()
		switch {
		case ultimo == 0 && time.Since(avvio) > 3*time.Minute:
			return nil // la pagina non si è mai aperta
		case ultimo != 0 && time.Since(time.Unix(0, ultimo)) > 45*time.Second:
			return nil // finestra chiusa
		}
	}
}
