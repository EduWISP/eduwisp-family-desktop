// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	NomeServizio      = "EduWISPFiglio"
	ChiaveDisinstalla = `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\EduWISPFiglio`
	// SYSTEM può tutto; amministratori e utenti possono solo vedere lo stato: niente arresto, modifica o cancellazione.
	SicurezzaServizio = "D:(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;SY)(A;;CCLCSWLOCRRC;;;BA)(A;;CCLCSWLOCRRC;;;IU)(A;;CCLCSWLOCRRC;;;SU)"
)

// CartellaWindows: di solito C:\Windows.
func CartellaWindows() string {
	if c := os.Getenv("SystemRoot"); c != "" {
		return c
	}
	return `C:\Windows`
}

func CartellaDati() string       { return filepath.Join(os.Getenv("ProgramData"), "EduWISP", "Figlio") }
func CartellaProgramma() string  { return filepath.Join(os.Getenv("ProgramFiles"), "EduWISP", "Figlio") }
func FileConfigurazione() string { return filepath.Join(CartellaDati(), "configurazione.json") }
func FileStato() string          { return filepath.Join(CartellaDati(), "stato.json") }

func esegui(nome string, arg ...string) error {
	out, err := exec.Command(nome, arg...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v %s", nome, strings.Join(arg, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func chiedi(r *bufio.Reader, domanda, predefinito string) string {
	if predefinito != "" {
		fmt.Printf("%s [%s]: ", domanda, predefinito)
	} else {
		fmt.Printf("%s: ", domanda)
	}
	riga, _ := r.ReadString('\n')
	riga = strings.TrimSpace(riga)
	if riga == "" {
		return predefinito
	}
	return riga
}

func copiaFile(da, a string) error {
	s, err := os.Open(da)
	if err != nil {
		return err
	}
	defer s.Close()
	d, err := os.Create(a)
	if err != nil {
		return err
	}
	if _, err := io.Copy(d, s); err != nil {
		d.Close()
		return err
	}
	return d.Close()
}

// Installa: collega il PC al figlio con il codice dato dal genitore e installa il servizio protetto.
func Installa(server, codice string) error {
	// Già installato: questo programma diventa una proposta di aggiornamento per il genitore.
	if esegui("sc.exe", "query", NomeServizio) == nil {
		fmt.Println("EduWISP è già installato: propongo questa versione come aggiornamento.")
		return AggiornaAMano("")
	}
	if esegui("net", "session") != nil {
		return fmt.Errorf("serve un amministratore: apri il Prompt dei comandi con «Esegui come amministratore»")
	}
	if _, err := os.Stat(FileConfigurazione()); err == nil {
		return fmt.Errorf("EduWISP è già installato su questo computer")
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Println("EduWISP Controllo familiare per Windows (" + Versione + ")")
	fmt.Println("Il genitore trova il codice nell'app EduWISP Genitore: Controllo familiare, il figlio, «Collega un dispositivo».")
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
	c, err := NuovaApi(server, "").Collega(codice, ("PC " + nome))
	if err != nil {
		return fmt.Errorf("collegamento non riuscito: %v", err)
	}
	fmt.Printf("Collegato a %s.\n", c.Figlio)

	exe, _ := os.Executable()
	for _, d := range []string{CartellaDati(), CartellaProgramma()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	destinazione := filepath.Join(CartellaProgramma(), "eduwisp-figlio.exe")
	if !strings.EqualFold(exe, destinazione) {
		if err := copiaFile(exe, destinazione); err != nil {
			return err
		}
	}
	if err := salvaJSON(FileConfigurazione(), Configurazione{Server: strings.TrimRight(server, "/"), Token: c.Token, Figlio: c.Figlio, Telefono: c.Telefono}); err != nil {
		return err
	}
	passi := [][]string{
		// Dati (con il token): solo SYSTEM. Prima la cartella con un permesso ereditabile,
		// poi i file che ci sono già ereditano (i flag (OI)(CI) valgono solo sulle cartelle).
		{"icacls", CartellaDati(), "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "/C", "/Q"},
		{"icacls", CartellaDati() + `\*`, "/reset", "/T", "/C", "/Q"},
		// Il programma tiene i permessi normali di Programmi (SYSTEM e amministratori pieni, utenti lettura).
		{"sc.exe", "create", NomeServizio, "binPath=", `"` + destinazione + `" servizio`, "start=", "auto", "DisplayName=", "EduWISP Controllo familiare"},
		{"sc.exe", "description", NomeServizio, "Controllo familiare EduWISP: regole del genitore su questo computer. Si toglie solo con il suo consenso."},
		{"sc.exe", "failure", NomeServizio, "reset=", "0", "actions=", "restart/2000/restart/2000/restart/2000"},
		{"sc.exe", "failureflag", NomeServizio, "1"},
		// Avvia il servizio PRIMA di applicare la protezione: dopo lo sdset
		// nemmeno l'amministratore che sta installando può più avviarlo
		// (solo SYSTEM, che lo fa comunque all'avvio di Windows).
		{"sc.exe", "start", NomeServizio},
		{"sc.exe", "sdset", NomeServizio, SicurezzaServizio},
		{"reg", "add", ChiaveDisinstalla, "/v", "DisplayName", "/t", "REG_SZ", "/d", "EduWISP Controllo familiare", "/f"},
		{"reg", "add", ChiaveDisinstalla, "/v", "Publisher", "/t", "REG_SZ", "/d", "EduWISP", "/f"},
		{"reg", "add", ChiaveDisinstalla, "/v", "DisplayVersion", "/t", "REG_SZ", "/d", Versione, "/f"},
		{"reg", "add", ChiaveDisinstalla, "/v", "UninstallString", "/t", "REG_SZ", "/d", `"` + destinazione + `" disinstalla`, "/f"},
		{"reg", "add", ChiaveDisinstalla, "/v", "NoModify", "/t", "REG_DWORD", "/d", "1", "/f"},
		{"reg", "add", ChiaveDisinstalla, "/v", "NoRepair", "/t", "REG_DWORD", "/d", "1", "/f"},
	}
	for _, p := range passi {
		if err := esegui(p[0], p[1:]...); err != nil {
			return err
		}
	}
	fmt.Println()
	fmt.Println("Fatto. Il controllo familiare è attivo e si avvia con Windows.")
	fmt.Println("Consiglio: usa per tuo figlio un account standard e tieni per te quello amministratore.")
	return nil
}

// Disinstalla: chiede il consenso del genitore tramite il servizio; senza consenso non tocca nulla.
func Disinstalla() error {
	if esegui("net", "session") != nil {
		return fmt.Errorf("serve un amministratore: apri il Prompt dei comandi con «Esegui come amministratore»")
	}
	r, err := parla(Segnalazione{Tipo: "rimozione"})
	if err != nil {
		return err
	}
	fmt.Println(r.Messaggio)
	if !r.Ok {
		return fmt.Errorf("disinstallazione non consentita")
	}
	for i := 0; i < 30; i++ {
		if esegui("sc.exe", "query", NomeServizio) != nil {
			break
		}
		time.Sleep(time.Second)
	}
	// Il programma in uso non si può cancellare subito: lo fa una riga di comando appena chiuso.
	cartella := filepath.Dir(CartellaProgramma())
	_ = exec.Command("cmd", "/c", "ping -n 3 127.0.0.1 >nul & rmdir /s /q \""+cartella+"\"").Start()
	fmt.Println("EduWISP è stato tolto da questo computer.")
	return nil
}
