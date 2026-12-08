// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

// Chiamate dirette alle funzioni di Windows, solo con la libreria standard di Go.

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	wtsapi32 = syscall.NewLazyDLL("wtsapi32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	userenv  = syscall.NewLazyDLL("userenv.dll")

	pWTSGetActiveConsoleSessionId  = kernel32.NewProc("WTSGetActiveConsoleSessionId")
	pProcessIdToSessionId          = kernel32.NewProc("ProcessIdToSessionId")
	pQueryFullProcessImageNameW    = kernel32.NewProc("QueryFullProcessImageNameW")
	pCreateNamedPipeW              = kernel32.NewProc("CreateNamedPipeW")
	pConnectNamedPipe              = kernel32.NewProc("ConnectNamedPipe")
	pDisconnectNamedPipe           = kernel32.NewProc("DisconnectNamedPipe")
	pFlushFileBuffers              = kernel32.NewProc("FlushFileBuffers")
	pGetNamedPipeClientProcessId   = kernel32.NewProc("GetNamedPipeClientProcessId")
	pGetTickCount                  = kernel32.NewProc("GetTickCount")
	pLocalFree                     = kernel32.NewProc("LocalFree")
	pStartServiceCtrlDispatcherW   = advapi32.NewProc("StartServiceCtrlDispatcherW")
	pRegisterServiceCtrlHandlerExW = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	pSetServiceStatus              = advapi32.NewProc("SetServiceStatus")
	pCreateProcessAsUserW          = advapi32.NewProc("CreateProcessAsUserW")
	pConvertSDDL                   = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	pGetTokenInformation           = advapi32.NewProc("GetTokenInformation")
	pWTSQueryUserToken             = wtsapi32.NewProc("WTSQueryUserToken")
	pWTSSendMessageW               = wtsapi32.NewProc("WTSSendMessageW")
	pWTSDisconnectSession          = wtsapi32.NewProc("WTSDisconnectSession")
	pWTSQuerySessionInformationW   = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pWTSFreeMemory                 = wtsapi32.NewProc("WTSFreeMemory")
	pGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcessId      = user32.NewProc("GetWindowThreadProcessId")
	pGetLastInputInfo              = user32.NewProc("GetLastInputInfo")
	pCreateEnvironmentBlock        = userenv.NewProc("CreateEnvironmentBlock")
	pDestroyEnvironmentBlock       = userenv.NewProc("DestroyEnvironmentBlock")
)

const (
	nessunaSessione        = 0xFFFFFFFF
	processQueryLimited    = 0x1000
	processTerminate       = 0x0001
	wtsConnectState        = 8
	wtsActive              = 0
	createUnicodeEnv       = 0x00000400
	createNoWindow         = 0x08000000
	mbOK                   = 0x0
	mbYesNo                = 0x4
	mbIconInformation      = 0x40
	mbIconQuestion         = 0x20
	mbSystemModal          = 0x1000
	mbSetForeground        = 0x10000
	idYes                  = 6
	errorPipeConnected     = 535
	pipeAccessDuplex       = 0x3
	pipeUnlimitedInstances = 255
	tokenGroupsClasse      = 2
	sidAmministratori      = "S-1-5-32-544"
)

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// SessioneConsole: la sessione di chi è seduto davanti al PC (nessunaSessione se nessuno).
func SessioneConsole() uint32 {
	r, _, _ := pWTSGetActiveConsoleSessionId.Call()
	return uint32(r)
}

func SessioneDi(pid uint32) (uint32, bool) {
	var s uint32
	r, _, _ := pProcessIdToSessionId.Call(uintptr(pid), uintptr(unsafe.Pointer(&s)))
	return s, r != 0
}

// SessioneAttiva: qualcuno ha aperto la sessione ed è davanti allo schermo (non scollegata).
func SessioneAttiva(s uint32) bool {
	var buf uintptr
	var n uint32
	r, _, _ := pWTSQuerySessionInformationW.Call(0, uintptr(s), wtsConnectState, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == 0 {
		return false
	}
	stato := *(*int32)(unsafe.Pointer(buf))
	pWTSFreeMemory.Call(buf)
	return stato == wtsActive
}

// PercorsoDi: percorso completo dell'eseguibile di un processo.
func PercorsoDi(pid uint32) (string, error) {
	h, err := syscall.OpenProcess(processQueryLimited, false, pid)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	r, _, e := pQueryFullProcessImageNameW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return "", e
	}
	return syscall.UTF16ToString(buf[:n]), nil
}

func Termina(pid uint32) error {
	h, err := syscall.OpenProcess(processTerminate, false, pid)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	return syscall.TerminateProcess(h, 1)
}

// Processo visto nell'elenco di sistema.
type Processo struct {
	Pid   uint32
	Nome  string
	Padre uint32
}

func Processi() []Processo {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var l []Processo
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		l = append(l, Processo{e.ProcessID, strings.ToLower(syscall.UTF16ToString(e.ExeFile[:])), e.ParentProcessID})
	}
	return l
}

// Messaggio: finestra di Windows nella sessione del figlio; con domanda=true aspetta la risposta (sì/no).
func Messaggio(s uint32, titolo, testo string, domanda bool, secondi uint32) bool {
	t, m := syscall.StringToUTF16(titolo), syscall.StringToUTF16(testo)
	stile := uintptr(mbIconInformation | mbSystemModal | mbSetForeground)
	if domanda {
		stile = mbYesNo | mbIconQuestion | mbSystemModal | mbSetForeground
	}
	var risposta uint32
	aspetta := uintptr(0)
	if domanda {
		aspetta = 1
	}
	pWTSSendMessageW.Call(0, uintptr(s), uintptr(unsafe.Pointer(&t[0])), uintptr((len(t)-1)*2),
		uintptr(unsafe.Pointer(&m[0])), uintptr((len(m)-1)*2), stile, uintptr(secondi), uintptr(unsafe.Pointer(&risposta)), aspetta)
	return risposta == idYes
}

// BloccaSessione riporta il PC alla schermata di accesso, senza chiudere i programmi del figlio.
func BloccaSessione(s uint32) {
	pWTSDisconnectSession.Call(0, uintptr(s), 0)
}

// AvviaNellaSessione avvia un programma come l'utente della sessione s, senza finestre.
func AvviaNellaSessione(s uint32, exe, argomenti string) error {
	var token syscall.Token
	if r, _, e := pWTSQueryUserToken.Call(uintptr(s), uintptr(unsafe.Pointer(&token))); r == 0 {
		return e
	}
	defer token.Close()
	var ambiente uintptr
	pCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&ambiente)), uintptr(token), 0)
	if ambiente != 0 {
		defer pDestroyEnvironmentBlock.Call(ambiente)
	}
	si := syscall.StartupInfo{Desktop: utf16(`winsta0\default`)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi syscall.ProcessInformation
	riga := syscall.StringToUTF16(`"` + exe + `" ` + argomenti)
	r, _, e := pCreateProcessAsUserW.Call(uintptr(token), uintptr(unsafe.Pointer(utf16(exe))), uintptr(unsafe.Pointer(&riga[0])),
		0, 0, 0, createUnicodeEnv|createNoWindow, ambiente, 0, uintptr(unsafe.Pointer(&si)), uintptr(unsafe.Pointer(&pi)))
	if r == 0 {
		return e
	}
	syscall.CloseHandle(pi.Thread)
	syscall.CloseHandle(pi.Process)
	return nil
}

// AmministratoreNellaSessione: l'utente della sessione s è nel gruppo Administrators. Con il
// controllo account (UAC) il token è filtrato ma il gruppo resta, «solo per negare»: conta lo stesso,
// perché con una conferma quell'utente diventa amministratore e può aggirare il controllo.
func AmministratoreNellaSessione(s uint32) (bool, error) {
	var token syscall.Token
	if r, _, e := pWTSQueryUserToken.Call(uintptr(s), uintptr(unsafe.Pointer(&token))); r == 0 {
		return false, e
	}
	defer token.Close()
	var n uint32
	pGetTokenInformation.Call(uintptr(token), tokenGroupsClasse, 0, 0, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return false, fmt.Errorf("gruppi dell'utente non leggibili")
	}
	buf := make([]byte, n)
	if r, _, e := pGetTokenInformation.Call(uintptr(token), tokenGroupsClasse, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), uintptr(unsafe.Pointer(&n))); r == 0 {
		return false, e
	}
	type sidAttributi struct {
		Sid       *syscall.SID
		Attributi uint32
	}
	type gruppiToken struct {
		Quanti uint32
		Gruppi [1]sidAttributi
	}
	g := (*gruppiToken)(unsafe.Pointer(&buf[0]))
	for _, ga := range unsafe.Slice(&g.Gruppi[0], g.Quanti) {
		if testo, err := ga.Sid.String(); err == nil && testo == sidAmministratori {
			return true, nil
		}
	}
	return false, nil
}

// --- agente: programma in primo piano e inattività --------------------------------------------

func PrimoPiano() uint32 {
	h, _, _ := pGetForegroundWindow.Call()
	if h == 0 {
		return 0
	}
	var pid uint32
	pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// SecondiInattivo: da quanto tempo non si usano tastiera e mouse.
func SecondiInattivo() uint32 {
	info := struct{ Size, Tempo uint32 }{Size: 8}
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0
	}
	ora, _, _ := pGetTickCount.Call()
	return (uint32(ora) - info.Tempo) / 1000
}

// --- canale tra agente e servizio (named pipe) --------------------------------------------------

const NomeCanale = `\\.\pipe\eduwisp-figlio`

// sicurezzaCanale: SYSTEM tutto, utenti interattivi e amministratori solo lettura e scrittura.
func sicurezzaCanale() (*syscall.SecurityAttributes, error) {
	var sd uintptr
	r, _, e := pConvertSDDL.Call(uintptr(unsafe.Pointer(utf16("D:P(A;;GA;;;SY)(A;;GRGW;;;IU)(A;;GRGW;;;BA)"))), 1, uintptr(unsafe.Pointer(&sd)), 0)
	if r == 0 {
		return nil, e
	}
	return &syscall.SecurityAttributes{Length: uint32(unsafe.Sizeof(syscall.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// NuovoCanale crea un'istanza del canale e aspetta che un client si colleghi.
func NuovoCanale(sa *syscall.SecurityAttributes) (syscall.Handle, error) {
	h, _, e := pCreateNamedPipeW.Call(uintptr(unsafe.Pointer(utf16(NomeCanale))), pipeAccessDuplex, 0, pipeUnlimitedInstances,
		4096, 4096, 0, uintptr(unsafe.Pointer(sa)))
	if syscall.Handle(h) == syscall.InvalidHandle {
		return 0, e
	}
	r, _, e := pConnectNamedPipe.Call(h, 0)
	if r == 0 && !errors.Is(e, syscall.Errno(errorPipeConnected)) {
		syscall.CloseHandle(syscall.Handle(h))
		return 0, e
	}
	return syscall.Handle(h), nil
}

// ScollegaCanale: prima di chiudere, fa arrivare al client tutto quello che è stato scritto.
func ScollegaCanale(h syscall.Handle) {
	pFlushFileBuffers.Call(uintptr(h))
	pDisconnectNamedPipe.Call(uintptr(h))
}

func ClienteDelCanale(h syscall.Handle) uint32 {
	var pid uint32
	pGetNamedPipeClientProcessId.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	return pid
}

// --- servizio di Windows ------------------------------------------------------------------------

type statoServizio struct {
	Tipo, Stato, Accettati, Uscita, UscitaSpecifica, Passo, Attesa uint32
}

const (
	serviceWin32OwnProcess = 0x10
	serviceRunning         = 4
	serviceStopped         = 1
	serviceStartPending    = 2
	acceptShutdown         = 0x4
	controlShutdown        = 5
	controlInterrogate     = 4
)

var (
	maniglia  uintptr
	spegnere  = make(chan struct{}, 1)
	fineCiclo = make(chan struct{})
)

func impostaStato(stato uint32) {
	s := statoServizio{Tipo: serviceWin32OwnProcess, Stato: stato}
	if stato == serviceRunning {
		// Niente «arresta»: il servizio si ferma solo con lo spegnimento o con la disinstallazione consentita.
		s.Accettati = acceptShutdown
	}
	pSetServiceStatus.Call(maniglia, uintptr(unsafe.Pointer(&s)))
}

func gestore(controllo, tipo, dati, contesto uintptr) uintptr {
	switch uint32(controllo) {
	case controlShutdown:
		select {
		case spegnere <- struct{}{}:
		default:
		}
	case controlInterrogate:
	}
	return 0
}

// AvviaServizio consegna il programma a Windows come servizio; ciclo gira finché non deve fermarsi.
func AvviaServizio(nome string, ciclo func(fermati <-chan struct{})) error {
	principale := syscall.NewCallback(func(argc uintptr, argv uintptr) uintptr {
		h, _, _ := pRegisterServiceCtrlHandlerExW.Call(uintptr(unsafe.Pointer(utf16(nome))), syscall.NewCallback(gestore), 0)
		maniglia = h
		impostaStato(serviceStartPending)
		impostaStato(serviceRunning)
		ciclo(spegnere)
		impostaStato(serviceStopped)
		close(fineCiclo)
		return 0
	})
	tabella := []struct {
		Nome *uint16
		Proc uintptr
	}{{utf16(nome), principale}, {nil, 0}}
	r, _, e := pStartServiceCtrlDispatcherW.Call(uintptr(unsafe.Pointer(&tabella[0])))
	if r == 0 {
		return e
	}
	return nil
}

func liberaLocale(p uintptr) { pLocalFree.Call(p) }
