// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
)

func TestConfrontoVersioni(t *testing.T) {
	piu := [][2]string{{"0.2.0", "0.1.0"}, {"0.1.1", "0.1.0"}, {"0.1.0", "0.1.0-alpha.1"},
		{"0.1.0-alpha.2", "0.1.0-alpha.1"}, {"v0.1.0", "0.0.9"}, {"1.0.0", "0.9.9"}}
	for _, c := range piu {
		if !PiuRecente(c[0], c[1]) {
			t.Errorf("%s dovrebbe essere piu recente di %s", c[0], c[1])
		}
		if PiuRecente(c[1], c[0]) {
			t.Errorf("%s NON dovrebbe essere piu recente di %s", c[1], c[0])
		}
	}
	if PiuRecente("0.1.0", "0.1.0") {
		t.Error("una versione non e piu recente di se stessa")
	}
}

// La chiave pubblica nell'app deve corrispondere alla chiave di firma del vault: una firma
// prodotta con la chiave privata (vault_update_ed25519_key) su una stringa nota si verifica qui.
func TestChiavePubblicaCorrisponde(t *testing.T) {
	pub, err := chiavePubblica()
	if err != nil {
		t.Fatal(err)
	}
	firma, _ := base64.StdEncoding.DecodeString(
		"JCiPb+j2E6ttXZJBLsZer1LvfJm7SDvdUaDK08DFc7qJ5OfgS3Vu4NnJl/N/mXf6rEHWHCy5P4pSmJaUCCr+Dg==")
	if !ed25519.Verify(pub, []byte("prova-firma-eduwisp"), firma) {
		t.Fatal("la chiave pubblica nell'app NON corrisponde alla chiave di firma del vault")
	}
	// Un contenuto diverso non deve verificarsi con la stessa firma.
	if ed25519.Verify(pub, []byte("prova-firma-eduwisX"), firma) {
		t.Fatal("una firma non deve valere per un contenuto diverso")
	}
}

// Come l'API di GitHub: l'elenco solo in JSON (con application/octet-stream risponde 415).
func TestControllaChiedeLElencoInJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := r.Header.Get("Accept"); a != "application/vnd.github+json" {
			http.Error(w, "Unsupported 'Accept' header", http.StatusUnsupportedMediaType)
			return
		}
		fmt.Fprint(w, `[{"tag_name":"v0.0.1","assets":[]}]`)
	}))
	defer srv.Close()
	prima := urlReleases
	urlReleases = srv.URL
	defer func() { urlReleases = prima }()
	agg, err := Controlla(filepath.Join(t.TempDir(), "nuovo.exe"))
	if err != nil || agg != nil {
		t.Fatalf("Controlla: %v %v", agg, err)
	}
}

// Un file qualsiasi (non firmato con la chiave EduWISP) non diventa mai un aggiornamento.
func TestVerificaFileRifiutaUnFileNonFirmato(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/firma" {
			fmt.Fprint(w, base64.StdEncoding.EncodeToString(make([]byte, 64)))
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v9.0.0","assets":[{"name":"%s.ed25519","browser_download_url":"%s/firma"}]}]`, NomeFileRelease(), srv.URL)
	}))
	defer srv.Close()
	prima := urlReleases
	urlReleases = srv.URL
	defer func() { urlReleases = prima }()
	if v, err := VerificaFile([]byte("MZ programma qualsiasi")); err == nil {
		t.Fatalf("accettato come %s", v)
	}
}

func TestAlpha10DopoAlpha9(t *testing.T) {
	if !PiuRecente("v0.1.0-alpha.10", "0.1.0-alpha.9") || PiuRecente("v0.1.0-alpha.9", "0.1.0-alpha.10") {
		t.Fatal("alpha.10 deve essere più recente di alpha.9")
	}
}

func TestSuffissiVersione(t *testing.T) {
	casi := []struct {
		a, b string
		ok   bool
	}{
		{"0.1.0-alpha.10", "0.1.0-alpha.9", true},
		{"0.1.0-alpha.9", "0.1.0-alpha.10", false},
		{"0.1.0-beta.1", "0.1.0-alpha.12", true},
		{"0.1.0", "0.1.0-alpha.12", true},
		{"0.1.0-alpha.2", "0.1.0-alpha.2", false},
		{"0.2.0-alpha.1", "0.1.0-alpha.11", true},
	}
	for _, c := range casi {
		if PiuRecente(c.a, c.b) != c.ok {
			t.Errorf("PiuRecente(%s, %s) dovrebbe essere %v", c.a, c.b, c.ok)
		}
	}
}

func TestNomeFileRelease(t *testing.T) {
	n := NomeFileRelease()
	if runtime.GOOS == "windows" && n != "eduwisp-figlio.exe" || runtime.GOOS != "windows" && n != "eduwisp-figlio-"+runtime.GOOS+"-"+runtime.GOARCH {
		t.Errorf("nome del file nella release: %q", n)
	}
}
