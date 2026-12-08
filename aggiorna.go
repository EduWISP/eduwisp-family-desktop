// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

// Aggiornamento automatico firmato da GitHub (ADR-0034): controlla le release, scarica il programma
// e la sua firma Ed25519, la verifica con la chiave pubblica qui sotto e, solo dopo che il genitore
// ha autorizzato (tramite il server), lo installa. Solo libreria standard.

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Chiave pubblica degli aggiornamenti EduWISP (vault_update_ed25519_key). Un programma scaricato
// vale solo se la sua firma .ed25519 si verifica con questa chiave.
const ChiavePubblicaAggiornamenti = "UXH6J0VqlcZFuMwmpeOSu6FG84QhqU1F1EbhgOYc5X8="

const RepoAggiornamenti = "EduWISP/eduwisp-family-desktop"

// NomeFileRelease: il programma di questo sistema tra i file di una release. Windows tiene il nome
// di sempre (i PC già installati cercano quello); gli altri hanno sistema e processore nel nome.
func NomeFileRelease() string {
	if runtime.GOOS == "windows" {
		return "eduwisp-figlio.exe"
	}
	return "eduwisp-figlio-" + runtime.GOOS + "-" + runtime.GOARCH
}

// NomeSistema: per l'intestazione User-Agent e i messaggi.
func NomeSistema() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	}
	return runtime.GOOS
}

type releaseGitHub struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Body       string `json:"body"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// Aggiornamento trovato su GitHub, scaricato e con la firma verificata.
type Aggiornamento struct {
	Versione  string
	Sicurezza bool
	File      string // percorso locale del nuovo programma, gia verificato
}

func chiavePubblica() (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(ChiavePubblicaAggiornamenti)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("chiave pubblica degli aggiornamenti non valida")
	}
	return ed25519.PublicKey(b), nil
}

// pezzi di una versione tipo "0.1.0-alpha.7": numeri, poi 1 se release piena, poi il suffisso.
func pezziVersione(v string) ([]int, int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	base, pre, _ := strings.Cut(v, "-")
	var nums []int
	for _, p := range strings.Split(base, ".") {
		n, _ := strconv.Atoi(p)
		nums = append(nums, n)
	}
	piena := 1
	if pre != "" {
		piena = 0
	}
	return nums, piena, pre
}

// PiuRecente: true se a e piu recente di b (0.2.0 > 0.1.0, 0.1.0 > 0.1.0-alpha.1).
func PiuRecente(a, b string) bool {
	na, pa, sa := pezziVersione(a)
	nb, pb, sb := pezziVersione(b)
	for i := 0; i < len(na) || i < len(nb); i++ {
		va, vb := 0, 0
		if i < len(na) {
			va = na[i]
		}
		if i < len(nb) {
			vb = nb[i]
		}
		if va != vb {
			return va > vb
		}
	}
	if pa != pb {
		return pa > pb
	}
	return suffissoPiuRecente(sa, sb)
}

// suffissoPiuRecente confronta «alpha.10» e «alpha.9» pezzo per pezzo, i numeri come numeri
// (come testo «alpha.10» verrebbe prima di «alpha.9» e l'aggiornamento non arriverebbe mai).
func suffissoPiuRecente(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		switch {
		case ea == nil && eb == nil:
			return na > nb
		case ea == nil:
			return false // un numero viene prima di un nome
		case eb == nil:
			return true
		default:
			return pa[i] > pb[i]
		}
	}
	return len(pa) > len(pb)
}

// Elenco delle release; variabile solo per i test.
var urlReleases = "https://api.github.com/repos/" + RepoAggiornamenti + "/releases?per_page=10"

// Accept: l'API di GitHub vuole JSON per l'elenco (con application/octet-stream risponde 415:
// era il guasto della 0.1.0-alpha.1-3, che non trovavano mai gli aggiornamenti).
const (
	acceptElenco = "application/vnd.github+json"
	acceptFile   = "application/octet-stream"
)

func scarica(client *http.Client, url, accept string, limite int64) ([]byte, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "EduWISP-Figlio-"+NomeSistema()+"/"+Versione)
	req.Header.Set("Accept", accept)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d da %s", res.StatusCode, url)
	}
	return io.ReadAll(io.LimitReader(res.Body, limite))
}

// Controlla cerca su GitHub una versione piu recente, la scarica e ne verifica la firma.
// Restituisce nil, nil se non c'e niente di nuovo (non e un errore).
// VerificaFile: il programma [exe] (per esempio scaricato a mano) è una release EduWISP più recente
// di questa, con la firma giusta? Restituisce la sua versione. Il file non viene mai eseguito:
// si confronta con la firma di ogni release nuova finché una corrisponde.
func VerificaFile(exe []byte) (string, error) {
	pub, err := chiavePubblica()
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 60 * time.Second}
	dati, err := scarica(client, urlReleases, acceptElenco, 1<<20)
	if err != nil {
		return "", err
	}
	var releases []releaseGitHub
	if err := json.Unmarshal(dati, &releases); err != nil {
		return "", err
	}
	for _, r := range releases {
		if r.Draft || !PiuRecente(r.Tag, Versione) {
			continue
		}
		for _, a := range r.Assets {
			if a.Name != NomeFileRelease()+".ed25519" {
				continue
			}
			firmaTxt, err := scarica(client, a.URL, acceptFile, 1024)
			if err != nil {
				return "", err
			}
			firma, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(firmaTxt)))
			if err == nil && ed25519.Verify(pub, exe, firma) {
				return strings.TrimPrefix(strings.TrimSpace(r.Tag), "v"), nil
			}
		}
	}
	return "", fmt.Errorf("questo file non è una versione di EduWISP più recente di %s con la firma valida", Versione)
}

func Controlla(destinazione string) (*Aggiornamento, error) {
	pub, err := chiavePubblica()
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 60 * time.Second}
	dati, err := scarica(client, urlReleases, acceptElenco, 1<<20)
	if err != nil {
		return nil, err
	}
	var releases []releaseGitHub
	if err := json.Unmarshal(dati, &releases); err != nil {
		return nil, err
	}
	for _, r := range releases {
		if r.Draft || !PiuRecente(r.Tag, Versione) {
			continue
		}
		var exeURL, firmaURL string
		for _, a := range r.Assets {
			if a.Name == NomeFileRelease() {
				exeURL = a.URL
			}
			if a.Name == NomeFileRelease()+".ed25519" {
				firmaURL = a.URL
			}
		}
		if exeURL == "" || firmaURL == "" {
			continue
		}
		exe, err := scarica(client, exeURL, acceptFile, 64<<20)
		if err != nil {
			return nil, err
		}
		firmaTxt, err := scarica(client, firmaURL, acceptFile, 1024)
		if err != nil {
			return nil, err
		}
		firma, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(firmaTxt)))
		if err != nil || !ed25519.Verify(pub, exe, firma) {
			// Firma non valida: e un evento di sicurezza, non si installa nulla.
			return nil, fmt.Errorf("firma dell'aggiornamento %s non valida", r.Tag)
		}
		if err := os.WriteFile(destinazione, exe, 0o755); err != nil {
			return nil, err
		}
		versione := strings.TrimPrefix(strings.TrimSpace(r.Tag), "v")
		sicurezza := strings.Contains(strings.ToUpper(r.Body), "EDUWISP-SICUREZZA")
		return &Aggiornamento{Versione: versione, Sicurezza: sicurezza, File: destinazione}, nil
	}
	return nil, nil
}
