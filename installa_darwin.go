// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build darwin

package main

// Installazione su macOS: il programma in /Library/EduWISP/Figlio, i dati (solo root) in
// /Library/Application Support/EduWISP/Figlio, il servizio come LaunchDaemon e l'agente come
// LaunchAgent per ogni utente che entra.

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// demone: il servizio parte con il Mac e, se si ferma per un errore o un aggiornamento,
// launchd lo riavvia. Si ferma per sempre solo con la disinstallazione consentita.
const demone = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>org.eduwisp.figlio</string>
	<key>ProgramArguments</key>
	<array><string>/Library/EduWISP/Figlio/eduwisp-figlio</string><string>servizio</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ThrottleInterval</key><integer>5</integer>
	<key>StandardErrorPath</key><string>/dev/null</string>
	<key>StandardOutPath</key><string>/dev/null</string>
</dict>
</plist>
`

// agente: launchd lo avvia a ogni accesso e lo riavvia se viene chiuso (non dopo un'uscita
// normale, per esempio quando il programma è stato aggiornato: allora lo riavvia il servizio).
const agente = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>org.eduwisp.figlio.agente</string>
	<key>ProgramArguments</key>
	<array><string>/Library/EduWISP/Figlio/eduwisp-figlio</string><string>agente</string></array>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
	<key>ProcessType</key><string>Interactive</string>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>ThrottleInterval</key><integer>5</integer>
	<key>StandardErrorPath</key><string>/dev/null</string>
	<key>StandardOutPath</key><string>/dev/null</string>
</dict>
</plist>
`

// Installato: il servizio di EduWISP c'è su questo Mac.
func Installato() bool {
	_, err := os.Stat(fileDemone)
	return err == nil
}

// Installa: collega il Mac al figlio con il codice dato dal genitore e installa il servizio.
func Installa(server, codice string) error {
	if Installato() {
		fmt.Println("EduWISP è già installato: propongo questa versione come aggiornamento.")
		return AggiornaAMano("")
	}
	if os.Geteuid() != 0 {
		return errors.New("serve un amministratore: scrivi «sudo ./" + NomeFileRelease() + " installa»")
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Println("EduWISP Controllo familiare per Mac (" + Versione + ")")
	fmt.Println("Il genitore trova il codice nell'app EduWISP Genitore: Controllo familiare, il figlio, «Collega un dispositivo».")
	fmt.Println("Questo Mac manda al server indicato solo il tempo d'uso dei programmi, le loro regole e le")
	fmt.Println("richieste di tempo del figlio. Mai la posizione, i file o quello che c'è sullo schermo.")
	fmt.Println()
	if server == "" {
		server = chiedi(in, "Server", "https://family.eduwisp.org")
	}
	if err := ServerValido(server); err != nil {
		return err
	}
	if codice == "" {
		codice = chiedi(in, "Codice di collegamento", "")
	}
	nome, _ := os.Hostname()
	nome = strings.TrimSuffix(nome, ".local")
	c, err := NuovaApi(server, "").Collega(codice, "Mac "+nome)
	if err != nil {
		return fmt.Errorf("collegamento non riuscito: %v", err)
	}
	fmt.Printf("Collegato a %s.\n", c.Figlio)

	if err := os.MkdirAll(CartellaDati(), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(CartellaDati(), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(CartellaProgramma(), 0o755); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	destinazione := filepath.Join(CartellaProgramma(), NomeEseguibile)
	if exe != destinazione {
		if err := copiaFile(exe, destinazione, 0o755); err != nil {
			return err
		}
	}
	if err := salvaJSON(FileConfigurazione(), Configurazione{Server: strings.TrimRight(server, "/"), Token: c.Token, Figlio: c.Figlio, Telefono: c.Telefono}); err != nil {
		return err
	}
	// launchd vuole i file di root e non scrivibili da altri.
	for f, testo := range map[string]string{fileDemone: demone, fileAgente: agente} {
		if err := os.WriteFile(f, []byte(testo), 0o644); err != nil {
			return err
		}
		if err := os.Chown(f, 0, 0); err != nil {
			return err
		}
	}
	_ = os.MkdirAll(filepath.Dir(collegamentoComando), 0o755)
	_ = os.Remove(collegamentoComando)
	_ = os.Symlink(destinazione, collegamentoComando)
	if err := esegui("/bin/launchctl", "bootstrap", "system", fileDemone); err != nil {
		return err
	}
	// L'agente parte subito per chi è davanti allo schermo; per gli altri al prossimo accesso.
	if uid := SessioneConsole(); uid != nessunaSessione {
		_ = esegui("/bin/launchctl", "bootstrap", "gui/"+strconv.FormatUint(uint64(uid), 10), fileAgente)
	}
	fmt.Println()
	fmt.Println("Fatto. Il controllo familiare è attivo e si avvia con il Mac: in alto a destra, nella")
	fmt.Println("barra dei menu, compare l'icona di EduWISP (per gli altri utenti al prossimo accesso).")
	fmt.Println("macOS può avvisare che «eduwisp-figlio» è stato aggiunto agli elementi di login: è normale.")
	fmt.Println("Consigli: per tuo figlio usa un account Standard (non amministratore) e tieni per te quello")
	fmt.Println("amministratore; in Impostazioni → Schermata bloccata scegli «Richiedi password: subito».")
	return nil
}
