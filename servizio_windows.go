// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"io"
	"log"
	"os"
	"os/exec"
	"time"
)

// Le parti del servizio che su Windows si fanno in modo diverso da Linux (servizio_linux.go).

const (
	NomeEseguibile       = "eduwisp-figlio.exe"
	EstensioneEseguibile = ".exe"
)

// DiSistemaQui: componente di Windows da non contare e non chiudere mai.
func DiSistemaQui(percorso string) bool { return DiSistema(percorso, CartellaWindows()) }

// SpegniComputer: spegnimento chiesto dal genitore, dopo il preavviso.
func SpegniComputer() error {
	return exec.Command("shutdown.exe", "/s", "/f", "/t", "0", "/c", "Spegnimento chiesto dal genitore (EduWISP)").Run()
}

// AgenteAttivo: c'è già un agente nella sessione di chi usa il PC.
func AgenteAttivo(sess uint32) bool {
	for _, p := range Processi() {
		if p.Nome == NomeEseguibile {
			if ps, ok := SessioneDi(p.Pid); ok && ps == sess {
				return true
			}
		}
	}
	return false
}

// AscoltaCanale riceve le segnalazioni dell'agente sul canale con nome, una connessione alla volta
// per ogni istanza; [gestisci] riceve la connessione e il processo che l'ha aperta.
func AscoltaCanale(gestisci func(rw io.ReadWriter, pid uint32)) {
	sa, err := sicurezzaCanale()
	if err != nil {
		log.Printf("canale: %v", err)
		return
	}
	for {
		h, err := NuovoCanale(sa)
		if err != nil {
			log.Printf("canale: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go func() {
			// Il canale si chiude una volta sola, con f.Close: chiuderlo anche a mano lasciava a Go una
			// seconda chiusura (alla pulizia della memoria) che poteva colpire un canale nuovo con lo
			// stesso numero, e la sua risposta andava persa («I/O operation aborted», EOF).
			f := os.NewFile(uintptr(h), "canale")
			defer func() {
				ScollegaCanale(h)
				_ = f.Close()
			}()
			gestisci(f, ClienteDelCanale(h))
		}()
	}
}

// ApriCanale: il lato dell'agente (o della finestra) per parlare con il servizio.
func ApriCanale() (io.ReadWriteCloser, error) { return os.OpenFile(NomeCanale, os.O_RDWR, 0) }

// TogliInstallazione: disinstallazione consentita. Toglie servizio, voce di disinstallazione e
// dati; i file del programma li cancella il comando che l'ha chiesta.
func TogliInstallazione() {
	_ = exec.Command("reg", "delete", ChiaveDisinstalla, "/f").Run()
	_ = exec.Command("icacls", CartellaProgramma(), "/reset", "/T", "/C", "/Q").Run()
	_ = exec.Command("sc.exe", "sdset", NomeServizio, "D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)").Run()
	_ = exec.Command("sc.exe", "delete", NomeServizio).Run()
	_ = os.RemoveAll(CartellaDati())
}

// AvviaInterfaccia: l'icona accanto all'orologio, con fumetti e finestra.
func AvviaInterfaccia() {
	if err := AvviaIcona(); err != nil {
		log.Printf("icona non disponibile: %v", err)
	}
}

// UnicoAgente: su Windows il servizio ne avvia uno solo per sessione.
func UnicoAgente() bool { return true }

// AgenteCieco: su Windows l'agente vede sempre la finestra in primo piano.
func AgenteCieco() bool { return false }

// AgenteDaChiudere: su Windows l'agente vecchio lo chiude l'aggiornamento stesso.
func AgenteDaChiudere(string) bool { return false }

// NostraFinestra: la finestra di EduWISP non conta come uso e non va chiusa.
func NostraFinestra(pid uint32) bool { return icona.Load().NostraFinestra(pid) }
