// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

const uso = `EduWISP Controllo familiare per Linux (Ubuntu e Debian con GNOME)

  sudo ./eduwisp-figlio-linux-amd64 installa [SERVER] [CODICE]
                                   collega il computer e installa il servizio
  eduwisp-figlio stato             versione del servizio e ultimo contatto con il server
  eduwisp-figlio aggiorna [FILE]   propone una versione nuova; si installa dopo «Autorizza» nell'app Genitore
  sudo eduwisp-figlio disinstalla  toglie tutto, solo con il consenso del genitore
`
