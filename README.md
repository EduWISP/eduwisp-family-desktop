<p align="center"><img src="https://raw.githubusercontent.com/EduWISP/.github/main/branding/eduwisp-mark.svg" alt="EduWISP" height="72"></p>

# eduwisp-family-desktop

**EduWISP Controllo familiare per computer** · *Family control for desktop computers*

Oggi per **Windows**; **Linux** (Ubuntu e Debian con GNOME) e **macOS** sono in preparazione, con la stessa logica comune. Il repository si chiamava `eduwisp-family-windows`. / *Windows today; Linux (Ubuntu/Debian GNOME) and macOS in progress. Formerly `eduwisp-family-windows`.*

Porta il controllo familiare di EduWISP ([ADR-0024](https://eduwisp.org/docs/decisioni/0024-controllo-familiare-completo/)) sul **computer Windows** del figlio: le stesse regole del telefono (tempo al giorno, pausa, notte, app bloccate, tempo extra), decise dal genitore nell'app EduWISP Genitore.

> 🧪 **Versione alpha, non per la produzione.** Solo dati di esempio.

🇬🇧 *Brings EduWISP family control to the child's Windows computer: same rules as the phone, set by the parent. **Alpha, not for production.***

## Com'è fatta / How it works

- Un solo programma, `eduwisp-figlio.exe`, scritto in Go con la **sola libreria standard**: nessuna dipendenza esterna da verificare.
- **Servizio di Windows** (come `SYSTEM`) che tiene il conto del tempo, chiede le regole al server e le applica. Il permesso del servizio (SDDL) è ristretto: nemmeno un amministratore può fermarlo, modificarlo o cancellarlo senza il consenso del genitore. Windows lo riavvia se il processo cade e resta attivo anche in modalità provvisoria.
- **Agente** nella sessione di chi usa il PC: dice al servizio quale programma è in primo piano e da quanto il figlio non tocca nulla. Se viene chiuso, il servizio lo riavvia.
- Le app vietate si chiudono con un messaggio. Pausa, notte e tempo finito riportano alla schermata di accesso, con la proposta di chiedere **15 minuti in più** al genitore.
- **Icona accanto all'orologio:** mostra il tempo che resta e avvisa a 10 e 5 minuti dalla fine. Un clic apre una piccola finestra (in Edge, modalità app) con il tempo di oggi, i programmi usati e i loro limiti: da lì il figlio chiede **minuti in più** per il PC o lo **sblocco di un programma** (per esempio Steam), con un motivo. Il genitore risponde dall'app EduWISP Genitore. La finestra è servita dall'agente solo su `127.0.0.1` con un token casuale; non decide nulla, le regole restano nel servizio. Mentre è in primo piano non conta come uso e non viene chiusa.
- **Spegnimento a distanza:** dall'app Genitore si fa spegnere il PC con un preavviso da 1 a 30 minuti; chi lo usa riceve un avviso per salvare (e un altro un minuto prima), poi Windows si spegne.
- **Vale per ogni account:** le regole si applicano a chiunque sia seduto davanti al PC, anche con un account creato dopo. L'account del figlio deve essere **Utente standard**: se chi usa il PC è amministratore, il genitore riceve un avviso, perché un amministratore può prendersi i permessi del servizio e aggirarlo. L'account amministratore lo tiene il genitore.
- **Disinstallazione solo con il consenso del genitore:** `eduwisp-figlio disinstalla` lo chiede al server; finché il genitore non conferma nell'app EduWISP Genitore, non si toglie nulla. Vale anche se l'utente è amministratore.
- **Trasparente:** nessun processo nascosto, nessuna iniezione in altri programmi, voce chiara in «App installate». Niente trucchi da malware (nessun processo «critico»): così gli antivirus non lo segnalano.

La posizione non viene raccolta su computer. I dati sono cifrati dal server come per il telefono; qui si conservano solo il token del collegamento (leggibile solo da `SYSTEM`) e il conto del tempo di oggi.

## Installare / Install

**Il modo semplice:** doppio clic su `eduwisp-figlio.exe`. Si apre una finestra: si scrive il codice di collegamento dato dall'app EduWISP Genitore («Collega un dispositivo») e si preme «Installa»; Windows chiede la conferma da amministratore. Se EduWISP è già installato, la stessa finestra propone «Aggiorna a questa versione» (si installa dopo «Autorizza» con impronta o PIN nell'app Genitore) o «Disinstalla» (con il consenso del genitore).

*Simple way: double-click `eduwisp-figlio.exe`, type the pairing code from the Parent app and press «Installa» (UAC prompt). If already installed, the same window offers update (parent authorizes with PIN) or uninstall (parent consent).*

Da riga di comando:

Il genitore trova il codice nell'app **EduWISP Genitore**: Controllo familiare → il figlio → «Collega un dispositivo». Poi, sul computer, come amministratore:

```
eduwisp-figlio installa https://family.example.org CODICE
```

## Costruire / Build

Dal codice, su qualsiasi sistema con Go ≥ 1.24:

```bash
# Facoltativo: icona, manifesto e versione nell'eseguibile (da winres/winres.json)
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o eduwisp-figlio.exe .
go test ./...
```

## Com'è organizzato / Layout

| File | Contenuto |
|---|---|
| `decisore.go` | Decide se un programma si può usare adesso (uguale all'app Android); con test |
| `regole.go` | Regole ricevute dal server |
| `api.go` | Client di `/api/family/v1/telefono/…` |
| `conteggio.go` | Tempo di oggi, giorno nuovo, stato su disco |
| `win.go` | Chiamate dirette a Windows (servizio, sessioni, canale) |
| `servizio.go` | Il servizio e l'agente |
| `icona_windows.go` | Icona accanto all'orologio e apertura della finestra |
| `finestra.go`, `risorse/finestra.html` | La finestra per chiedere tempo o un programma |
| `installatore_windows.go`, `risorse/installa.html` | Finestra del doppio clic: installa, aggiorna, disinstalla |
| `riepilogo.go` | Tempo e programmi di oggi mostrati nella finestra; con test |
| `installa.go` | Installazione e disinstalazione con consenso |

## Privacy

Il programma è sempre visibile (icona accanto all'orologio) e invia dati **solo al server della famiglia indicato durante l'installazione** (per esempio `family.eduwisp.org`, o un server EduWISP Family della famiglia stessa): nome del computer, tempo d'uso di oggi per programma, elenco dei programmi usati, stato delle protezioni, versione e richieste di tempo. La posizione il computer non la invia mai. Per gli aggiornamenti legge l'elenco delle release da GitHub ([informativa di GitHub](https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement)) e installa solo file firmati, dopo l'autorizzazione del genitore ([ADR-0034](https://eduwisp.org/docs/decisioni/0034-aggiornamenti-automatici/)). Nessun altro sistema riceve informazioni. Informativa del servizio: [eduwisp.org](https://eduwisp.org).

🇬🇧 *The program is always visible and sends data **only to the family server chosen at installation**: computer name, today's usage per program, list of programs used, protection status, version and time requests (never location). It reads the release list from GitHub for updates and installs only signed files after the parent's approval. No other system receives information.*

## Code signing policy

Free code signing provided by [SignPath.io](https://about.signpath.io), certificate by [SignPath Foundation](https://signpath.org) *(richiesta in corso / application pending)*.

- Autori e revisori / *Committers and reviewers*: [membri dell'organizzazione EduWISP](https://github.com/orgs/EduWISP/people)
- Approvatori / *Approvers*: [proprietari dell'organizzazione EduWISP](https://github.com/orgs/EduWISP/people?query=role%3Aowner) (Michele Salerno)

Ogni release è costruita dalla CI di GitHub a partire da questo repository e firmata solo dopo l'approvazione manuale di un approvatore. Gli aggiornamenti automatici sono firmati anche con la chiave Ed25519 del progetto. / *Every release is built by GitHub Actions from this repository and signed only after manual approval.*

## Licenza / License

**AGPL-3.0-or-later**, con termini aggiuntivi (sezione 7): vedi [LICENSE](LICENSE) e [NOTICE.md](NOTICE.md). I contributi richiedono il DCO (`git commit -s`).
