// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Lettura delle risposte dei comandi di macOS (ioreg, lsappinfo, kern.procargs2). Senza vincolo
// di sistema, così i test girano anche su Linux e Windows.

var (
	reUtenteIoreg = regexp.MustCompile(`"kCGSSessionUserIDKey"=(\d+)`)
	rePid         = regexp.MustCompile(`"pid"\s*=\s*(\d+)`)
	reInattivo    = regexp.MustCompile(`"HIDIdleTime"\s*=\s*(\d+)`)
)

// leggiConsole legge da «ioreg -n Root -d1» l'utente davanti allo schermo e se lo schermo è
// bloccato. Con più utenti collegati (cambio rapido) conta solo quello sulla console.
func leggiConsole(out string) (uid uint32, bloccata, ok bool) {
	i := strings.Index(out, `"IOConsoleUsers" = (`)
	if i < 0 {
		return 0, false, false
	}
	elenco := out[i:]
	if j := strings.Index(elenco, "})"); j >= 0 {
		elenco = elenco[:j+1]
	}
	for _, utente := range strings.Split(elenco, "},{") {
		if !strings.Contains(utente, `"kCGSSessionOnConsoleKey"=Yes`) {
			continue
		}
		m := reUtenteIoreg.FindStringSubmatch(utente)
		if m == nil {
			continue
		}
		n, err := strconv.ParseUint(m[1], 10, 32)
		if err != nil {
			continue
		}
		return uint32(n), strings.Contains(utente, `"CGSSessionScreenIsLocked"=Yes`), true
	}
	return 0, false, false
}

// leggiProcargs: [argc int32][percorso\0][\0…][argv[0]\0 … argv[argc-1]\0][ambiente…].
func leggiProcargs(b []byte) (string, []string, error) {
	if len(b) < 4 {
		return "", nil, errors.New("argomenti del processo non leggibili")
	}
	argc := int(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
	resto := b[4:]
	i := bytes.IndexByte(resto, 0)
	if i <= 0 {
		return "", nil, errors.New("argomenti del processo non leggibili")
	}
	exe := string(resto[:i])
	resto = resto[i:]
	for len(resto) > 0 && resto[0] == 0 {
		resto = resto[1:]
	}
	var arg []string
	for len(arg) < argc && len(resto) > 0 {
		j := bytes.IndexByte(resto, 0)
		if j < 0 {
			arg = append(arg, string(resto))
			break
		}
		arg = append(arg, string(resto[:j]))
		resto = resto[j+1:]
	}
	return exe, arg, nil
}

// leggiPid: il pid da «lsappinfo info -only pid …» ("pid"=123).
func leggiPid(out string) (uint32, bool) {
	m := rePid.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseUint(m[1], 10, 32)
	return uint32(n), err == nil && n > 0
}

// leggiInattivo: i secondi da «ioreg -c IOHIDSystem» ("HIDIdleTime" = nanosecondi).
func leggiInattivo(out string) (uint32, bool) {
	m := reInattivo.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	ns, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return uint32(min(ns/1e9, 0xFFFFFFFF)), true
}
