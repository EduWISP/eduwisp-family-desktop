// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

import (
	"bufio"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed estensione
var estensione embed.FS

// unitaSystemd: il servizio parte con il computer e, se si ferma per un errore o un aggiornamento,
// riparte dopo 2 secondi. Si ferma per sempre solo dopo la disinstallazione consentita.
const unitaSystemd = `[Unit]
Description=EduWISP Controllo familiare
Documentation=https://github.com/EduWISP/eduwisp-family-desktop
After=network-online.target systemd-logind.service
Wants=network-online.target

[Service]
ExecStart=/usr/lib/eduwisp-figlio/eduwisp-figlio servizio
Restart=always
RestartSec=2
RestartPreventExitStatus=7
SuccessExitStatus=7

[Install]
WantedBy=multi-user.target
`

// avvioSessione: GNOME avvia l'agente a ogni accesso (se manca, lo avvia il servizio).
const avvioSessione = `[Desktop Entry]
Type=Application
Name=EduWISP Controllo familiare
Exec=/usr/lib/eduwisp-figlio/eduwisp-figlio agente
NoDisplay=true
X-GNOME-Autostart-enabled=true
X-GNOME-AutoRestart=true
`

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

// copiaFile copia passando da un file temporaneo: il programma in uso non si sovrascrive mai.
func copiaFile(da, a string, permessi os.FileMode) error {
	s, err := os.Open(da)
	if err != nil {
		return err
	}
	defer s.Close()
	tmp := a + ".nuovo"
	d, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, permessi)
	if err != nil {
		return err
	}
	if _, err := io.Copy(d, s); err != nil {
		d.Close()
		return err
	}
	if err := d.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, a)
}

// Installato: il servizio di EduWISP c'è su questo computer.
func Installato() bool {
	_, err := os.Stat(fileUnita)
	return err == nil
}

// installaEstensione copia l'estensione di GNOME Shell per tutti gli utenti.
func installaEstensione() error {
	return fs.WalkDir(estensione, "estensione/"+UUIDEstensione, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := filepath.Join(cartellaEstensione, strings.TrimPrefix(p, "estensione/"+UUIDEstensione))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		b, err := estensione.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0o644)
	})
}

// Installa: collega il computer al figlio con il codice dato dal genitore e installa il servizio.
func Installa(server, codice string) error {
	if Installato() {
		fmt.Println("EduWISP è già installato: propongo questa versione come aggiornamento.")
		return AggiornaAMano("")
	}
	if os.Geteuid() != 0 {
		return errors.New("serve un amministratore: scrivi «sudo ./eduwisp-figlio-linux-amd64 installa»")
	}
	if _, err := exec.LookPath("loginctl"); err != nil {
		return errors.New("manca systemd-logind: questa versione funziona su Ubuntu e Debian con GNOME")
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Println("EduWISP Controllo familiare per Linux (" + Versione + ")")
	fmt.Println("Il genitore trova il codice nell'app EduWISP Genitore: Controllo familiare, il figlio, «Collega un dispositivo».")
	fmt.Println("Questo computer manda al server indicato solo il tempo d'uso dei programmi, le loro regole e le")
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
	c, err := NuovaApi(server, "").Collega(codice, "PC "+nome)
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
	if err := installaEstensione(); err != nil {
		return fmt.Errorf("estensione di GNOME: %v", err)
	}
	for f, testo := range map[string]string{fileUnita: unitaSystemd, fileAvvioSessione: avvioSessione} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f, []byte(testo), 0o644); err != nil {
			return err
		}
	}
	_ = os.Remove(collegamentoComando)
	_ = os.Symlink(destinazione, collegamentoComando)
	for _, p := range [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "--now", NomeServizio + ".service"},
	} {
		if err := esegui(p[0], p[1:]...); err != nil {
			return err
		}
	}
	fmt.Println()
	fmt.Println("Fatto. Il controllo familiare è attivo e si avvia con il computer.")
	fmt.Println("Esci e rientra nella sessione (o riavvia): in alto a destra compare l'icona di EduWISP.")
	fmt.Println("Consiglio: per tuo figlio usa un account senza «sudo» e tieni per te quello amministratore.")
	return nil
}

// Disinstalla: chiede il consenso del genitore tramite il servizio; senza consenso non tocca nulla.
func Disinstalla() error {
	if os.Geteuid() != 0 {
		return errors.New("serve un amministratore: scrivi «sudo eduwisp-figlio disinstalla»")
	}
	r, err := parla(Segnalazione{Tipo: "rimozione"})
	if err != nil {
		return err
	}
	if !r.Ok {
		return errors.New(r.Messaggio)
	}
	fmt.Println(r.Messaggio)
	for i := 0; i < 30 && Installato(); i++ {
		time.Sleep(time.Second)
	}
	fmt.Println("EduWISP è stato tolto da questo computer. L'icona in alto sparisce alla prossima uscita dalla sessione.")
	return nil
}

// MostraStato: la diagnosi del servizio, per capire se funziona e quando ha parlato con il server.
func MostraStato() error {
	r, err := parla(Segnalazione{Tipo: "diagnosi"})
	if err != nil {
		return err
	}
	if r.Diagnosi == nil {
		return errors.New("il servizio EduWISP non risponde")
	}
	d := r.Diagnosi
	fmt.Printf("Versione del servizio: %s\nAvviato: %s\nCollegato: %v (%s)\nUltimo contatto con il server: %s\n",
		d.Versione, d.Avviato, d.Collegato, d.Server, d.UltimoContatto)
	if d.UltimoErrore != "" {
		fmt.Printf("Ultimo errore (dal %s): %s\n", d.ErroreDal, d.UltimoErrore)
	}
	return nil
}
