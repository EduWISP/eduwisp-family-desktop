// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	_ "embed"
	"errors"
	"log"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Icona accanto all'orologio, nell'agente che gira nella sessione del figlio. Mostra il tempo che
// resta e apre la finestra (finestra.go) per chiedere minuti in più o un programma bloccato.
// L'agente non decide niente: le regole restano nel servizio, che gira come SYSTEM.

var (
	shell32 = syscall.NewLazyDLL("shell32.dll")

	pShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	pRegisterClassExW         = user32.NewProc("RegisterClassExW")
	pCreateWindowExW          = user32.NewProc("CreateWindowExW")
	pDefWindowProcW           = user32.NewProc("DefWindowProcW")
	pGetMessageW              = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessageW         = user32.NewProc("DispatchMessageW")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenuW              = user32.NewProc("AppendMenuW")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pShowWindow               = user32.NewProc("ShowWindow")
	pFindWindowW              = user32.NewProc("FindWindowW")
	pGetWindowTextW           = user32.NewProc("GetWindowTextW")
	pGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
)

var (
	//go:embed risorse/icona-16.png
	icona16 []byte
	//go:embed risorse/icona-20.png
	icona20 []byte
	//go:embed risorse/icona-24.png
	icona24 []byte
	//go:embed risorse/icona-32.png
	icona32 []byte
	//go:embed risorse/icona-48.png
	icona48 []byte
)

const (
	wmApp          = 0x8000
	wmIcona        = wmApp + 1
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmContextMenu  = 0x007B
	nimAdd         = 0
	nimModify      = 1
	nimDelete      = 2
	nifMessage     = 0x01
	nifIcon        = 0x02
	nifTip         = 0x04
	nifInfo        = 0x10
	niifInfo       = 0x01
	niifWarning    = 0x02
	mfString       = 0x0000
	mfGrayed       = 0x0001
	mfSeparator    = 0x0800
	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100
	swRestore      = 9
	smCxSmIcon     = 49
	comandoApri    = 1
	comandoChiedi  = 2
	titoloFinestra = "EduWISP" // il <title> di risorse/finestra.html
)

type notifyIconData struct {
	CbSize           uint32
	Wnd              uintptr
	ID               uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State, StateMask uint32
	Info             [256]uint16
	Versione         uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GUID             [16]byte
	BalloonIcon      uintptr
}

type wndClassEx struct {
	CbSize                 uint32
	Style                  uint32
	WndProc                uintptr
	ClsExtra, WndExtra     int32
	Instance, Icon, Cursor uintptr
	Background             uintptr
	MenuName, ClassName    *uint16
	IconSm                 uintptr
}

type msg struct {
	Wnd     uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}

func copia(dst []uint16, s string) {
	u := syscall.StringToUTF16(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

// Icona: lo stato condiviso fra la finestra nascosta (thread di Windows) e il resto dell'agente.
type Icona struct {
	wnd         uintptr
	icona       uintptr
	taskbar     uint32 // "TaskbarCreated": Esplora risorse è ripartito, l'icona va rimessa
	url         string
	edge        atomic.Uint32 // pid della finestra aperta in Edge (modalità app)
	mu          sync.Mutex
	ultimo      *Riepilogo
	avvisatoA   int64                // ultima soglia di minuti avvisata con il fumetto
	preavvisi   map[string]time.Time // preavvisi di 2 minuti già mostrati e quando
	giornoVisto string
}

var icona atomic.Pointer[Icona]

func caricaIcona() uintptr {
	lato, _, _ := pGetSystemMetrics.Call(smCxSmIcon)
	dati := icona16
	for _, c := range []struct {
		lato uintptr
		png  []byte
	}{{20, icona20}, {24, icona24}, {32, icona32}, {48, icona48}} {
		if lato >= c.lato {
			dati = c.png
		}
	}
	// I PNG sono accettati come immagini di icona (Windows Vista e successivi).
	h, _, _ := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&dati[0])), uintptr(len(dati)), 1, 0x00030000, 0, 0, 0)
	return h
}

func (ic *Icona) notifica(azione uintptr, flags uint32, tip, titolo, testo string, avviso bool) {
	d := notifyIconData{Wnd: ic.wnd, ID: 1, Flags: flags, CallbackMessage: wmIcona, Icon: ic.icona}
	d.CbSize = uint32(unsafe.Sizeof(d))
	copia(d.Tip[:], tip)
	if flags&nifInfo != 0 {
		copia(d.InfoTitle[:], titolo)
		copia(d.Info[:], testo)
		d.InfoFlags = niifInfo
		if avviso {
			d.InfoFlags = niifWarning
		}
	}
	pShellNotifyIconW.Call(azione, uintptr(unsafe.Pointer(&d)))
}

func (ic *Icona) aggiungi() {
	ic.notifica(nimAdd, nifMessage|nifIcon|nifTip, ic.suggerimento(), "", "", false)
}

func (ic *Icona) suggerimento() string {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	return "EduWISP · " + rigaTempo(ic.ultimo)
}

// aggiorna chiede il riepilogo al servizio: suggerimento dell'icona e fumetti a 10 e 5 minuti.
func (ic *Icona) aggiorna() {
	r, err := parla(Segnalazione{Tipo: "riepilogo"})
	if err != nil || r.Riepilogo == nil {
		return
	}
	rp := r.Riepilogo
	oggi := time.Now().Format("2006-01-02")
	ic.mu.Lock()
	ic.ultimo = rp
	if ic.giornoVisto != oggi {
		ic.giornoVisto, ic.avvisatoA = oggi, 0
	}
	soglia := int64(0)
	if rp.Stato == Libero && rp.Rimasti != nil {
		for _, s := range []int64{5, 10} {
			if *rp.Rimasti <= s*60 && *rp.Rimasti > 0 {
				soglia = s
				break
			}
		}
	}
	// Il preavviso di 2 minuti (programma, tempo di oggi, notte) vale più dei fumetti a 10 e 5.
	pv := rp.Preavviso
	if pv != nil {
		if quando, ok := ic.preavvisi[pv.Chiave]; ok && time.Since(quando) < 3*time.Minute {
			pv = nil // già mostrato per questo blocco; con tempo in più torna al prossimo
		} else {
			if ic.preavvisi == nil {
				ic.preavvisi = map[string]time.Time{}
			}
			ic.preavvisi[pv.Chiave] = time.Now()
		}
	}
	fumetto := soglia != 0 && (ic.avvisatoA == 0 || soglia < ic.avvisatoA)
	if fumetto {
		ic.avvisatoA = soglia
	} else if soglia == 0 && rp.Rimasti != nil && *rp.Rimasti > 10*60 {
		ic.avvisatoA = 0 // il genitore ha dato tempo in più: si riparte
	}
	ic.mu.Unlock()
	tip := ic.suggerimento()
	if pv != nil {
		ic.notifica(nimModify, nifTip|nifInfo, tip, pv.Titolo, pv.Testo, true)
		return
	}
	if fumetto {
		ic.notifica(nimModify, nifTip|nifInfo, tip, "Restano "+strconv.FormatInt(soglia, 10)+" minuti",
			"Salva quello che stai facendo. Se ti serve più tempo, chiedilo dall'icona EduWISP.", true)
		return
	}
	ic.notifica(nimModify, nifTip, tip, "", "", false)
}

func (ic *Icona) menu() {
	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	ic.mu.Lock()
	riga := rigaTempo(ic.ultimo)
	ic.mu.Unlock()
	pAppendMenuW.Call(m, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(utf16(riga))))
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	pAppendMenuW.Call(m, mfString, comandoApri, uintptr(unsafe.Pointer(utf16("Apri EduWISP"))))
	pAppendMenuW.Call(m, mfString, comandoChiedi, uintptr(unsafe.Pointer(utf16("Chiedi più tempo…"))))
	var p struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	// Senza primo piano il menu non si chiude cliccando altrove (nota di Microsoft su Shell_NotifyIcon).
	pSetForegroundWindow.Call(ic.wnd)
	cmd, _, _ := pTrackPopupMenu.Call(m, tpmRightButton|tpmReturnCmd, uintptr(p.X), uintptr(p.Y), 0, ic.wnd, 0)
	if cmd == comandoApri || cmd == comandoChiedi {
		go ic.apri()
	}
}

func (ic *Icona) proc(wnd, messaggio, wp, lp uintptr) uintptr {
	switch uint32(messaggio) {
	case wmIcona:
		switch uint32(lp & 0xFFFF) {
		case wmLButtonUp:
			go ic.apri()
		case wmRButtonUp, wmContextMenu:
			ic.menu()
		}
		return 0
	case ic.taskbar:
		ic.aggiungi()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(wnd, messaggio, wp, lp)
	return r
}

// apri mostra la finestra: se è già aperta la porta davanti, altrimenti la apre in Edge (modalità app).
func (ic *Icona) apri() {
	if w, _, _ := pFindWindowW.Call(0, uintptr(unsafe.Pointer(utf16(titoloFinestra)))); w != 0 {
		pShowWindow.Call(w, swRestore)
		pSetForegroundWindow.Call(w)
		return
	}
	// Senza Edge si apre il browser predefinito (la finestra però conta come uso del browser).
	cmd, err := ApriFinestraApp(ic.url, "finestra", 440, 780)
	if err != nil || cmd == nil {
		if err != nil {
			log.Printf("finestra non aperta: %v", err)
		}
		return
	}
	// Il pid resta anche quando il processo lanciato esce: la finestra può vivere in un suo figlio.
	ic.edge.Store(uint32(cmd.Process.Pid))
	go func() { _ = cmd.Wait() }()
}

// NostraFinestra: la finestra in primo piano è quella di EduWISP aperta dall'agente.
// Non conta come uso e non si chiude, anche se Edge per il figlio è bloccato o il tempo è finito.
func (ic *Icona) NostraFinestra(pid uint32) bool {
	lanciato := uint32(0)
	if ic != nil {
		lanciato = ic.edge.Load()
	}
	if pid == 0 || lanciato == 0 {
		return false
	}
	h, _, _ := pGetForegroundWindow.Call()
	var b [64]uint16
	n, _, _ := pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	if syscall.UTF16ToString(b[:n]) != titoloFinestra {
		return false
	}
	if pid == lanciato {
		return true
	}
	// Edge può passare la finestra a un suo processo figlio e chiudere quello lanciato.
	for _, p := range Processi() {
		if p.Pid == pid {
			return p.Nome == "msedge.exe" && p.Padre == lanciato
		}
	}
	return false
}

// fonteServizio: la finestra parla con il servizio attraverso il canale protetto.
type fonteServizio struct{}

func (fonteServizio) Riepilogo() (Riepilogo, error) {
	r, err := parla(Segnalazione{Tipo: "riepilogo"})
	if err != nil {
		return Riepilogo{}, err
	}
	if r.Riepilogo == nil {
		return Riepilogo{}, errors.New("il servizio EduWISP non risponde")
	}
	return *r.Riepilogo, nil
}

func (fonteServizio) Chiedi(q Richiesta) (string, error) {
	r, err := parla(Segnalazione{Tipo: "chiedi", Richiesta: &q})
	if err != nil {
		return "", err
	}
	if !r.Ok {
		return "", errors.New(r.Messaggio)
	}
	return r.Messaggio, nil
}

// AvviaIcona crea l'icona e resta nel ciclo dei messaggi di Windows (non ritorna).
func AvviaIcona() error {
	runtime.LockOSThread()
	f, err := NuovaFinestra(fonteServizio{})
	if err != nil {
		return err
	}
	url, err := f.Avvia()
	if err != nil {
		return err
	}
	ic := &Icona{url: url, icona: caricaIcona()}
	classe := utf16("EduWISPIcona")
	wc := wndClassEx{WndProc: syscall.NewCallback(func(w, m, wp, lp uintptr) uintptr { return ic.proc(w, m, wp, lp) }), ClassName: classe}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, e := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return e
	}
	t, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	ic.taskbar = uint32(t)
	// Finestra nascosta (mai mostrata): riceve i clic sull'icona.
	w, _, e := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(classe)), uintptr(unsafe.Pointer(utf16("EduWISP"))), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if w == 0 {
		return e
	}
	ic.wnd = w
	icona.Store(ic)
	ic.aggiungi()
	go func() {
		for {
			ic.aggiorna()
			// Ogni 5 secondi: il preavviso di 2 minuti deve arrivare in tempo.
			time.Sleep(5 * time.Second)
		}
	}()
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	ic.notifica(nimDelete, 0, "", "", "", false)
	return nil
}
