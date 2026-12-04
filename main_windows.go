// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"fmt"
	"os"
)

const uso = `EduWISP Controllo familiare per Windows

  eduwisp-figlio installa [SERVER] [CODICE]   collega il computer e installa il servizio (amministratore)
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
	case "disinstalla":
		err = Disinstalla()
	default:
		fmt.Print(uso)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Errore:", err)
		fmt.Println("Premi Invio per chiudere.")
		fmt.Scanln()
		os.Exit(1)
	}
	if comando == "installa" || comando == "disinstalla" {
		fmt.Println("Premi Invio per chiudere.")
		fmt.Scanln()
	}
}
