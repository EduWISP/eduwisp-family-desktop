// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"testing"
	"time"
)

func ore(h, m int) time.Time { return time.Date(2026, 12, 5, h, m, 0, 0, time.Local) }
func intero(v int) *int      { return &v }

func TestLibero(t *testing.T) {
	r := Regole{}
	if m := Valuta("chrome.exe", &r, nil, ore(10, 0)); m != Libero {
		t.Fatal(m)
	}
}

func TestEssenzialiMaiBloccati(t *testing.T) {
	r := Regole{PausaFino: ore(23, 0).Format(time.RFC3339), AppBloccate: []string{"explorer.exe"}}
	for _, p := range []string{"explorer.exe", "eduwisp-figlio.exe", "lockapp.exe"} {
		if m := Valuta(p, &r, nil, ore(10, 0)); m != Libero {
			t.Fatal(p, m)
		}
	}
	if m := Valuta("chrome.exe", &r, nil, ore(10, 0)); m != Pausa {
		t.Fatal(m)
	}
}

func TestNotteACavalloDellaMezzanotte(t *testing.T) {
	r := Regole{NotteDalle: "21:30", NotteFino: "07:00"}
	casi := map[time.Time]Motivo{ore(22, 0): Notte, ore(6, 59): Notte, ore(7, 0): Libero, ore(21, 29): Libero}
	for quando, atteso := range casi {
		if m := Valuta("chrome.exe", &r, nil, quando); m != atteso {
			t.Fatal(quando, m)
		}
	}
	if Generale(&r, nil, ore(23, 0)) != Notte {
		t.Fatal("notte generale")
	}
}

func TestLimitiEdExtra(t *testing.T) {
	r := Regole{LimiteGiornaliero: intero(60), LimitiApp: map[string]int{"gioco.exe": 30}}
	uso := map[string]int64{"gioco.exe": 30 * 60}
	if m := Valuta("gioco.exe", &r, uso, ore(10, 0)); m != LimiteApp {
		t.Fatal(m)
	}
	if m := Valuta("word.exe", &r, uso, ore(10, 0)); m != Libero {
		t.Fatal(m)
	}
	// 15 minuti in più solo per il gioco: non consumano il tempo degli altri programmi.
	r.TempoExtraApp = map[string][]ExtraApp{"gioco.exe": {{Da: 1800, Minuti: 15}}}
	if m := Valuta("gioco.exe", &r, uso, ore(10, 0)); m != Libero {
		t.Fatal(m)
	}
	uso["word.exe"] = 60 * 60
	if m := Generale(&r, uso, ore(10, 0)); m != LimiteGiornaliero {
		t.Fatal(m)
	}
	// L'uso sugli altri dispositivi conta per il limite complessivo.
	r2 := Regole{LimiteGiornaliero: intero(60), UsoAltri: map[string]int64{"org.app": 3600}}
	if m := Generale(&r2, nil, ore(10, 0)); m != LimiteGiornaliero {
		t.Fatal(m)
	}
	r2.LimiteGiornaliero, r2.LimiteDispositivo = nil, intero(10)
	if v, ok := Rimanenti(map[string]int64{"word.exe": 300}, &r2); !ok || v != 300 {
		t.Fatal(v, ok)
	}
}

func TestNuoveESoloScelte(t *testing.T) {
	approvate := []string{"word.exe"}
	r := Regole{AppApprovate: &approvate}
	if Valuta("nuovo.exe", &r, nil, ore(10, 0)) != Nuova || Valuta("word.exe", &r, nil, ore(10, 0)) != Libero {
		t.Fatal("approvazione")
	}
	r = Regole{SoloScelte: true, AppScelte: []string{"word.exe"}, LimitiApp: map[string]int{"gioco.exe": 10}}
	if Valuta("altro.exe", &r, nil, ore(10, 0)) != Bloccata || Valuta("gioco.exe", &r, nil, ore(10, 0)) != Libero {
		t.Fatal("solo scelte")
	}
}

func TestProgrammaERegole(t *testing.T) {
	if Programma(`C:\Program Files\Google\Chrome\Application\Chrome.EXE`) != "chrome.exe" {
		t.Fatal("nome")
	}
	r, err := leggiRegole([]byte(`{"versione":3,"limite_giornaliero":null,"app_approvate":null,"giorno":"2026-12-04","tempo_extra_oggi":10}`))
	if err != nil || r.Versione != 3 || r.LimiteGiornaliero != nil || r.AppApprovate != nil {
		t.Fatal(err, r)
	}
	if r.Per("2026-12-05").TempoExtraOggi != 0 || r.Per("2026-12-04").TempoExtraOggi != 10 {
		t.Fatal("giorno")
	}
	if !r.Protetta() {
		t.Fatal("protetta")
	}
}

func TestProgrammiDiSistema(t *testing.T) {
	win := `C:\Windows`
	casi := map[string]bool{
		`C:\Windows\System32\csrss.exe`:                            true,
		`C:\WINDOWS\system32\wwahost.exe`:                          true,
		`C:\Windows\SystemApps\Microsoft.Windows.Search\x.exe`:     true,
		`C:\Windows\System32\cmd.exe`:                              false,
		`C:\Windows\System32\notepad.exe`:                          false,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`:    false,
		`C:\Users\a\AppData\Local\Microsoft\OneDrive\OneDrive.exe`: false,
		`D:\Giochi\csrss.exe`:                                      true, // nome noto: mai chiuso
		`C:\WindowsGiochi\gioco.exe`:                               false,
	}
	for percorso, atteso := range casi {
		if DiSistema(percorso, win) != atteso {
			t.Errorf("%s: atteso %v", percorso, atteso)
		}
	}
}

func TestStatoSenzaSistema(t *testing.T) {
	s := NuovoStato()
	s.Giorno = "2026-12-06"
	s.Nomi = map[string]string{"csrss.exe": "Csrss", "wwahost.exe": "Wwahost", "onedrive.exe": "Onedrive", "explorer.exe": "Explorer"}
	s.Uso = map[string]int64{"csrss.exe": 4, "onedrive.exe": 10}
	s.AppInviate = 4
	s.TogliSistema()
	uso, app := s.DaInviare()
	if len(app) != 1 || app[0].Pacchetto != "onedrive.exe" {
		t.Fatalf("app: %v", app)
	}
	if len(uso) != 1 || uso[0].Pacchetto != "onedrive.exe" {
		t.Fatalf("uso: %v", uso)
	}
}

func TestSpegnimento(t *testing.T) {
	alle := "2026-12-07T20:30:00.123456+00:00"
	ora, _ := time.Parse(time.RFC3339, alle)
	casi := []struct {
		fatto  string
		adesso time.Time
		atteso AzioneSpegni
	}{
		{"", ora.Add(-5 * time.Minute), SpegniAvvisa},
		{"", ora, SpegniOra},
		{"", ora.Add(9 * time.Minute), SpegniOra},
		{"", ora.Add(2 * time.Hour), SpegniScaduto}, // riacceso dopo: non si rispegne
		{alle, ora.Add(time.Minute), SpegniNiente},  // già fatto
	}
	for i, c := range casi {
		if a, _ := Spegnimento(alle, c.fatto, c.adesso); a != c.atteso {
			t.Errorf("caso %d: %v, atteso %v", i, a, c.atteso)
		}
	}
	if a, _ := Spegnimento("", "", ora); a != SpegniNiente {
		t.Error("senza richiesta non si spegne")
	}
	if a, _ := Spegnimento("non-una-data", "", ora); a != SpegniNiente {
		t.Error("data non valida")
	}
}

func TestPrimaDelBlocco(t *testing.T) {
	mezzogiorno := time.Date(2026, 12, 8, 12, 0, 0, 0, time.Local)
	trenta, centoventi := 30, 120
	r := &Regole{LimitiApp: map[string]int{"steam.exe": trenta}, LimiteGiornaliero: &centoventi}
	if s, m, ok := PrimaDelBlocco("steam.exe", r, map[string]int64{"steam.exe": 28 * 60}, mezzogiorno); !ok || s != 120 || m != LimiteApp {
		t.Errorf("limite del programma: %d %s %v", s, m, ok)
	}
	uso := map[string]int64{"steam.exe": 10 * 60, "chrome.exe": 109 * 60}
	if s, m, _ := PrimaDelBlocco("steam.exe", r, uso, mezzogiorno); s != 60 || m != LimiteGiornaliero {
		t.Errorf("tempo di oggi: %d %s", s, m)
	}
	notte := &Regole{NotteDalle: "12:02", NotteFino: "07:00"}
	if s, m, _ := PrimaDelBlocco("chrome.exe", notte, nil, mezzogiorno); s != 120 || m != Notte {
		t.Errorf("notte: %d %s", s, m)
	}
	if _, _, ok := PrimaDelBlocco("chrome.exe", &Regole{}, nil, mezzogiorno); ok {
		t.Error("senza limiti non c'è preavviso")
	}
}
