// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"encoding/binary"
	"testing"
)

// Risposta di «ioreg -n Root -d1» con due utenti (cambio rapido): conta solo quello sulla console.
const ioregDueUtenti = `+-o Root  <class IORegistryEntry, id 0x100000100, retain 31>
    {
      "IOKitBuildVersion" = "Darwin Kernel Version 24.1.0"
      "IOConsoleLocked" = No
      "IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=No,"kSCSecuritySessionID"=100010,"kCGSSessionUserNameKey"="mamma","kCGSSessionUserIDKey"=502,"kCGSessionLoginDoneKey"=Yes},{"kCGSSessionOnConsoleKey"=Yes,"kSCSecuritySessionID"=100008,"kCGSSessionUserNameKey"="miky","kCGSSessionUserIDKey"=501,"CGSSessionScreenIsLocked"=Yes,"kCGSessionLoginDoneKey"=Yes})
      "IORegistryPlanes" = {"IOService"="IOService"}
    }
`

func TestLeggiConsole(t *testing.T) {
	uid, bloccata, ok := leggiConsole(ioregDueUtenti)
	if !ok || uid != 501 || !bloccata {
		t.Fatalf("console: %d %v %v", uid, bloccata, ok)
	}
	if _, _, ok := leggiConsole(`"IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=No,"kCGSSessionUserIDKey"=501})`); ok {
		t.Error("nessuno sulla console: niente sessione")
	}
	uid, bloccata, ok = leggiConsole(`"IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=Yes,"kCGSSessionUserIDKey"=503,"kCGSessionLoginDoneKey"=Yes})`)
	if !ok || uid != 503 || bloccata {
		t.Errorf("sbloccata: %d %v %v", uid, bloccata, ok)
	}
	if _, _, ok := leggiConsole("niente"); ok {
		t.Error("testo senza utenti")
	}
}

func TestLeggiProcargs(t *testing.T) {
	b := binary.LittleEndian.AppendUint32(nil, 2)
	b = append(b, "/Applications/Steam.app/Contents/MacOS/steam_osx\x00\x00\x00\x00"...)
	b = append(b, "/Applications/Steam.app/Contents/MacOS/steam_osx\x00-silent\x00PATH=/usr/bin\x00"...)
	exe, arg, err := leggiProcargs(b)
	if err != nil || exe != "/Applications/Steam.app/Contents/MacOS/steam_osx" || len(arg) != 2 || arg[1] != "-silent" {
		t.Fatalf("procargs: %q %q %v", exe, arg, err)
	}
	if Programma(exe) != "steam_osx" {
		t.Error(Programma(exe))
	}
	if _, _, err := leggiProcargs([]byte{1, 0}); err == nil {
		t.Error("dati troppo corti")
	}
}

func TestLeggiPidEInattivo(t *testing.T) {
	if pid, ok := leggiPid(`"pid"=4321`); !ok || pid != 4321 {
		t.Error(pid, ok)
	}
	if _, ok := leggiPid(""); ok {
		t.Error("senza app in primo piano")
	}
	out := `  |   "HIDIdleTime" = 125000000000
  |   "HIDIdleTime" = 1`
	if s, ok := leggiInattivo(out); !ok || s != 125 {
		t.Error(s, ok)
	}
}
