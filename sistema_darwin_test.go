// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build darwin

package main

// Prove su un Mac vero (CI di GitHub, macos-latest): letture dal kernel e dai comandi di sistema.

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProcessoAttualeDalKernel(t *testing.T) {
	pid := uint32(os.Getpid())
	exe, arg, err := argomentiProcesso(pid)
	mio, _ := os.Executable()
	if err != nil || exe != mio || len(arg) == 0 {
		t.Fatalf("procargs2: %q %q %v (atteso %q)", exe, arg, err, mio)
	}
	if uid, ok := SessioneDi(pid); !ok || uid != uint32(os.Getuid()) {
		t.Errorf("utente del processo: %d %v", uid, ok)
	}
	if p := processoPadre(pid); p != uint32(os.Getppid()) {
		t.Errorf("padre: %d, atteso %d", p, os.Getppid())
	}
	if _, ok := SessioneDi(0); ok {
		t.Error("pid 0")
	}
}

func TestProgrammiDiSistemaMac(t *testing.T) {
	for percorso, sistema := range map[string]bool{
		"/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder": true,
		"/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock":     true,
		"/usr/libexec/trustd": true,
		"/System/Applications/Calculator.app/Contents/MacOS/Calculator":           false,
		"/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal":     false,
		"/Applications/Steam.app/Contents/MacOS/steam_osx":                        false,
		"/System/Applications/System Settings.app/Contents/MacOS/System Settings": true,
	} {
		if DiSistemaQui(percorso) != sistema {
			t.Errorf("%s: di sistema %v", percorso, !sistema)
		}
	}
}

// Sul Mac della CI c'è un utente collegato: i comandi rispondono senza errori.
func TestComandiDiMacOS(t *testing.T) {
	s := sessioneAttuale()
	t.Logf("console: uid %d, bloccata %v", s.uid, s.bloccata)
	t.Logf("primo piano: pid %d (cieco %v), inattivo %d s", PrimoPiano(), AgenteCieco(), SecondiInattivo())
	if admin, err := AmministratoreNellaSessione(uint32(os.Getuid())); err != nil {
		t.Errorf("amministratore: %v", err)
	} else {
		t.Logf("utente attuale amministratore: %v", admin)
	}
	if n := nomeDaApp("calculator"); n == "" {
		t.Error("nome della Calcolatrice non trovato")
	} else {
		t.Logf("calculator → %q (%d app)", n, len(nomiApp))
	}
}

// Icona e finestra: AppleScript per JavaScript li compila senza errori.
func TestScriptJXA(t *testing.T) {
	for _, f := range []string{"risorse/mac/icona.js", "risorse/mac/finestra.js"} {
		out, err := exec.Command("/usr/bin/osacompile", "-l", "JavaScript", "-o", filepath.Join(t.TempDir(), "x.scpt"), f).CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v %s", f, err, out)
		}
	}
	out, err := exec.Command("/usr/bin/osacompile", "-o", filepath.Join(t.TempDir(), "d.scpt"), "-e", dialogo).CombinedOutput()
	if err != nil {
		t.Errorf("dialogo: %v %s", err, out)
	}
}
