// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"fmt"
	"os"
)

// console: stdin è un vero terminale (la persona ha aperto il programma), non una pipe o un servizio.
func console() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func pausa() {
	if console() {
		fmt.Println("Premi Invio per chiudere.")
		fmt.Scanln()
	}
}

const uso = `EduWISP Controllo familiare per Windows

  eduwisp-figlio installa [SERVER] [CODICE]   collega il computer e installa il servizio (amministratore)
  eduwisp-figlio aggiorna [FILE]              propone una versione nuova; si installa dopo «Autorizza» nell'app Genitore
  eduwisp-figlio disinstalla                  toglie tutto, solo con il consenso del genitore (amministratore)
`

func main() {
	comando := ""
	if len(os.Args) > 1 {
		comando = os.Args[1]
	}
	var err error
	switch comando {
	case "servizio":
		Servizio()
	case "agente":
		Agente()
	case "installa":
		server, codice := "", ""
		if len(os.Args) > 2 {
			server = os.Args[2]
		}
		if len(os.Args) > 3 {
			codice = os.Args[3]
		}
		err = Installa(server, codice)
	case "aggiorna":
		file := ""
		if len(os.Args) > 2 {
			file = os.Args[2]
		}
		err = AggiornaAMano(file)
		pausa()
	case "disinstalla":
		err = Disinstalla()
	default:
		fmt.Print(uso)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Errore:", err)
		pausa()
		os.Exit(1)
	}
	if comando == "installa" || comando == "disinstalla" {
		pausa()
	}
}
