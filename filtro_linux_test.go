// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Prova dal vivo delle regole di rete: solo come root, in uno spazio di rete e di file a parte
// (unshare), con EDUWISP_PROVA_DAL_VIVO=<indirizzo del DNS finto>. Vedi ci/prova-filtro-linux.sh.
func TestLinuxDalVivo(t *testing.T) {
	finto := os.Getenv("EDUWISP_PROVA_DAL_VIVO")
	if finto == "" || os.Geteuid() != 0 {
		t.Skip("prova dal vivo: ci/prova-filtro-linux.sh")
	}
	// DNS finto della «rete»: risponde 10.0.0.<lunghezza del nome>.
	c, err := net.ListenPacket("udp", finto+":53")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		buf := make([]byte, 512)
		for {
			n, da, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			if d, ok := leggiDomanda(buf[:n]); ok {
				_, _ = c.WriteTo(rispostaIndirizzi(buf[:n], d, []recordDns{{tipoA, 60, []byte{10, 0, 0, byte(len(d.nome))}}}), da)
			}
		}
	}()
	// Una lista «adulti» già scaricata, con la sua versione.
	b := bloomDi("adulti.example")
	_ = os.MkdirAll(cartellaFiltro(), 0o700)
	_ = os.WriteFile(filepath.Join(cartellaFiltro(), "adulti.bloom"), b.bit, 0o600)
	_ = os.WriteFile(filepath.Join(cartellaFiltro(), "adulti.bloom.versione"), []byte("v1"), 0o600)
	fw, _ := filtroDiProva()
	fw.Liste = map[string]InfoLista{"adulti": {Versione: "v1", Bit: b.m, Funzioni: b.k}}
	f := NuovoFiltro(nil)
	f.Allinea(fw, nil, time.Now())
	if !f.Funziona() {
		t.Fatalf("filtro non applicato: %v", f.errore)
	}
	if got := strings.Join(f.server, ","); got != finto {
		t.Fatalf("DNS della rete: %q", got)
	}
	// Come un utente qualunque: le richieste passano dal filtro anche se vanno al DNS della rete.
	// Nomi assoluti (con il punto): senza, glibc riprova con il dominio del computer.
	risolvi := func(nome string) string {
		out, _ := exec.Command("setpriv", "--reuid=65534", "--regid=65534", "--clear-groups", "getent", "ahostsv4", nome+".").Output()
		if f := strings.Fields(string(out)); len(f) > 0 {
			return f[0]
		}
		return ""
	}
	if ip := risolvi("wikipedia.org"); ip != "10.0.0."+strconv.Itoa(len("wikipedia.org")) {
		t.Errorf("wikipedia.org: %q", ip)
	}
	if ip := risolvi("video.adulti.example"); ip != "" {
		t.Errorf("sito per adulti risolto: %q", ip)
	}
	if ip := risolvi("www.google.com"); ip != "10.0.0."+strconv.Itoa(len("forcesafesearch.google.com")) {
		t.Errorf("ricerca sicura: %q", ip)
	}
	if _, err := os.Stat("/etc/opt/chrome/policies/managed/" + nomeCriteri); err != nil {
		t.Error("criterio di Chrome non scritto")
	}
	f.Spegni()
	if out, _ := exec.Command(comandoSistema("nft"), "list", "tables").Output(); strings.Contains(string(out), tabellaFiltro) {
		t.Error("tabella nftables rimasta dopo lo spegnimento")
	}
	if ip := risolvi("video.adulti.example"); ip == "" {
		t.Error("filtro spento: il sito doveva risolversi")
	}
}
