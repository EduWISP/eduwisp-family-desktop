<p align="center"><img src="https://raw.githubusercontent.com/EduWISP/.github/main/branding/eduwisp-mark.svg" alt="EduWISP" height="72"></p>

# eduwisp-family-desktop

**EduWISP Controllo familiare per computer** · *Family control for desktop computers*

Per **Windows**, **Linux** (Ubuntu e Debian con GNOME) e **Mac** (macOS 13 e successivi, versione di prova non ancora firmata da Apple), con la stessa logica comune. Il repository si chiamava `eduwisp-family-windows`. / *Windows, Linux (Ubuntu/Debian GNOME) and Mac (macOS 13+, preview, not yet Apple-signed). Formerly `eduwisp-family-windows`.*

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

### Linux (Ubuntu e Debian con GNOME)

- Lo stesso programma, `eduwisp-figlio-linux-amd64` (o `-arm64`), installato in `/usr/lib/eduwisp-figlio`.
- **Servizio systemd** come `root`: stesse regole, stesso conto del tempo, stessi aggiornamenti firmati e autorizzati dal genitore. Se si ferma per un errore, systemd lo riavvia; si ferma per sempre solo dopo la disinstallazione consentita.
- **Agente** nella sessione GNOME del figlio (avviato da GNOME all'accesso; se manca, lo avvia il servizio). Parla con il servizio su un socket Unix: il kernel dice al servizio quale processo c'è dall'altra parte, e il servizio accetta solo il suo stesso programma.
- **Estensione di GNOME Shell** `figlio@eduwisp.org` (GNOME 45–49): con Wayland solo GNOME sa quale finestra è in primo piano, e l'estensione lo dice all'agente. Mostra anche, in alto a destra, il tempo che resta e un menu per aprire la finestra di EduWISP e chiedere tempo in più. Con X11 l'agente può usare anche `xprop`. Se l'estensione viene spenta con Wayland, il tempo continua a contare per il computer e il genitore riceve l'avviso «protezione spenta».
- Avvisi a 10 e 5 minuti e preavviso di 2 minuti come notifiche di GNOME; messaggi e domande con `zenity`; blocco con `loginctl lock-session`; spegnimento con `systemctl poweroff`.
- Il programma in primo piano si chiude con `SIGTERM` (può salvare) e, dopo 3 secondi, `SIGKILL`. Mai i processi di `root` né i componenti di sistema (GNOME Shell, `/usr/libexec`, …).
- L'account del figlio **non deve avere `sudo`**: se chi usa il PC è nei gruppi `sudo`, `admin` o `wheel`, il genitore riceve un avviso. Anche l'amministratore resta sotto le regole.

*Linux: systemd root service, agent in the GNOME session talking over a Unix socket (peer checked with SO_PEERCRED), and a GNOME Shell extension for the focused window (required on Wayland) and the top-bar indicator. The child account must not have sudo.*

### Mac (macOS 13 e successivi)

- Lo stesso programma, `eduwisp-figlio-darwin-arm64` (Apple Silicon) o `-amd64` (Intel), installato in `/Library/EduWISP/Figlio`; i dati, leggibili solo da `root`, in `/Library/Application Support/EduWISP/Figlio`.
- **Servizio** come `root` (LaunchDaemon `org.eduwisp.figlio`): stesse regole, stesso conto del tempo, stessi aggiornamenti firmati e autorizzati dal genitore. launchd lo riavvia se si ferma; si ferma per sempre solo con la disinstallazione consentita.
- **Agente** nella sessione del figlio (LaunchAgent `org.eduwisp.figlio.agente`, avviato a ogni accesso e riavviato se viene chiuso). Legge l'app in primo piano con `lsappinfo` e l'inattività con `ioreg`; parla con il servizio su un socket Unix, e il kernel dice al servizio quale processo c'è dall'altra parte.
- **Icona nella barra dei menu** e **finestra di EduWISP** sono piccoli programmi JavaScript per Automazione (`osascript`, parte di macOS): niente da installare e **nessun permesso speciale** (né Accessibilità né Registrazione schermo).
- Avvisi nel Centro Notifiche; messaggi e domande con `osascript`; blocco spegnendo lo schermo (`pmset displaysleepnow`: con «Richiedi password: subito» torna la richiesta della password); spegnimento con `shutdown`.
- I processi di `root` e i componenti di macOS (Finder, Dock, `/System/Library`, `/usr`) non si contano e non si chiudono mai; le app in `/System/Applications` (Calcolatrice, Terminale, …) si regolano come le altre.
- L'account del figlio deve essere **Standard**: se chi usa il Mac è amministratore, il genitore riceve un avviso. Anche l'amministratore resta sotto le regole. macOS mostra EduWISP tra gli elementi di login (Impostazioni → Generali → Elementi login): se il figlio spegne l'agente da lì, il genitore riceve l'avviso «protezione spenta».
- **Non firmato da Apple** (per ora): va scaricato dal Terminale con `curl`, come sotto, perché macOS blocca i programmi non firmati scaricati con il browser.

*Mac: root LaunchDaemon, per-user LaunchAgent, Unix socket with LOCAL_PEERPID, foreground app via lsappinfo, idle via ioreg, menu bar icon and window in JXA (no TCC permissions needed). Not Apple-signed yet: download with curl.*

### Filtro dei siti per età / Age-based website filter (ADR-0042)

- Il servizio ha un piccolo **risolutore DNS** che decide sui **nomi dei siti** con le regole del genitore e le liste per categoria scaricate dal server della famiglia (filtri di Bloom, gli stessi del telefono). Le richieste consentite vanno al DNS della rete; i siti bloccati risultano «inesistenti». Ricerca sicura forzata su Google, YouTube, Bing e DuckDuckGo. Il server **non vede la navigazione**: riceve solo il nome di un sito bloccato (al massimo una volta all'ora per sito).
- **Windows:** il risolutore ascolta su `127.0.0.1` e `::1`; il servizio li imposta come DNS di ogni scheda di rete attiva e rimette quelli di prima quando il filtro si spegne. Criteri di Chrome, Edge, Brave e Firefox contro il DNS cifrato (i browser mostrano «gestito dalla tua organizzazione»).
- **Linux:** il risolutore ascolta su `127.0.2.53`; una tabella nftables (`inet eduwisp_filtro`, oppure iptables se manca nft) manda lì le richieste DNS che escono dal computer, tranne quelle di root; DNS su IPv6 e DNS su TLS degli altri utenti rifiutati. Criteri gestiti per Chrome, Chromium, Brave ed Edge; per Firefox `/etc/firefox/policies/policies.json` solo se non c'è già.
- **Mac:** il risolutore ascolta su `127.0.0.1`, impostato come DNS di ogni servizio di rete con `networksetup` (rimesso com'era allo spegnimento); criteri di Firefox nell'app se mancano.
- Il figlio riceve un avviso a ogni blocco e nella finestra di EduWISP vede i siti bloccati di recente, con «Chiedi» per chiedere al genitore di aprirne uno. Dai 18 anni il filtro si spegne (resta solo se lo sceglie il ragazzo). Protezione `web_filter`: avviso al genitore se il filtro non funziona.
- Limiti: guarda solo i nomi, non le pagine; un programma che usa un DNS cifrato con indirizzi scritti nel codice lo aggira; se il servizio è fermo, i nomi non si risolvono finché non riparte (il sistema lo riavvia da solo).

*The service runs a small DNS resolver that decides on website names with the parent's rules and per-category Bloom-filter lists from the family server; allowed queries go to the network DNS, blocked names return NXDOMAIN; safe search enforced. Windows: 127.0.0.1/::1 set as DNS on every active adapter (restored when off) plus browser policies against DoH. Linux: listens on 127.0.2.53 with an nftables table redirecting non-root DNS traffic. Mac: networksetup. The child is notified and can ask the parent to open a site from the EduWISP window. Only blocked site names reach the server.*

La posizione non viene raccolta su computer. I dati sono cifrati dal server come per il telefono; qui si conservano solo il token del collegamento (leggibile solo da `SYSTEM`) e il conto del tempo di oggi.

## Installare / Install

**Il modo semplice:** doppio clic su `eduwisp-figlio.exe`. Si apre una finestra: si scrive il codice di collegamento dato dall'app EduWISP Genitore («Collega un dispositivo») e si preme «Installa»; Windows chiede la conferma da amministratore. Se EduWISP è già installato, la stessa finestra propone «Aggiorna a questa versione» (si installa dopo «Autorizza» con impronta o PIN nell'app Genitore) o «Disinstalla» (con il consenso del genitore).

*Simple way: double-click `eduwisp-figlio.exe`, type the pairing code from the Parent app and press «Installa» (UAC prompt). If already installed, the same window offers update (parent authorizes with PIN) or uninstall (parent consent).*

Da riga di comando:

Il genitore trova il codice nell'app **EduWISP Genitore**: Controllo familiare → il figlio → «Collega un dispositivo». Poi, sul computer, come amministratore:

```
eduwisp-figlio installa https://family.example.org CODICE
```

### Linux

Il genitore trova il codice nell'app **EduWISP Genitore**. Sul computer, da un account con `sudo`:

```bash
chmod +x eduwisp-figlio-linux-amd64
sudo ./eduwisp-figlio-linux-amd64 installa https://family.example.org CODICE
```

Poi esci e rientra nella sessione: in alto a destra compare l'icona di EduWISP. Servono `loginctl` (systemd), `zenity`, `notify-send` e `gdbus` (già presenti in Ubuntu e Debian con GNOME). Altri comandi: `eduwisp-figlio stato`, `eduwisp-figlio aggiorna [FILE]`, `sudo eduwisp-figlio disinstalla` (con il consenso del genitore).

### Mac

Il genitore trova il codice nell'app **EduWISP Genitore**. Sul Mac, nel Terminale, da un account amministratore (Mac Intel: `darwin-amd64` al posto di `darwin-arm64`):

```bash
V=v0.1.3-alpha.1   # la versione scelta dalla pagina delle release
curl -LO https://github.com/EduWISP/eduwisp-family-desktop/releases/download/$V/eduwisp-figlio-darwin-arm64
chmod +x eduwisp-figlio-darwin-arm64
sudo ./eduwisp-figlio-darwin-arm64 installa https://family.example.org CODICE
```

L'icona di EduWISP compare subito nella barra dei menu (per gli altri utenti al prossimo accesso). Altri comandi: `eduwisp-figlio stato`, `eduwisp-figlio aggiorna [FILE]`, `sudo eduwisp-figlio disinstalla` (con il consenso del genitore).

## Costruire / Build

Dal codice, su qualsiasi sistema con Go ≥ 1.24:

```bash
# Facoltativo: icona, manifesto e versione nell'eseguibile (da winres/winres.json)
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o eduwisp-figlio.exe .
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o eduwisp-figlio-linux-amd64 .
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
| `servizio.go` | Il servizio e l'agente (comuni a Windows, Linux e Mac) |
| `unix_comune.go`, `comandi_unix.go` | Comuni a Linux e Mac: canale, servizio, chiusura dei programmi, comandi |
| `servizio_windows.go` | Le parti del servizio proprie di Windows |
| `sistema_linux.go` | Linux: sessioni (logind), processi, socket, systemd, messaggi |
| `agente_linux.go` | Linux: programma in primo piano, icona dell'estensione, avvisi, finestra |
| `installa_linux.go`, `main_linux.go` | Linux: installazione, disinstallazione, comandi |
| `estensione/figlio@eduwisp.org/` | Estensione di GNOME Shell (primo piano e icona in alto) |
| `sistema_darwin.go`, `testi_mac.go` | Mac: console, processi dal kernel, launchd, messaggi |
| `agente_darwin.go`, `nomi_darwin.go` | Mac: app in primo piano, inattività, icona, finestra, nomi delle app |
| `installa_darwin.go`, `main_darwin.go` | Mac: installazione e comandi |
| `risorse/mac/icona.js`, `risorse/mac/finestra.js` | Mac: icona nella barra dei menu e finestra (JXA) |
| `ci/server-finto.py` | Server finto per la prova sul Mac della CI (dati di esempio) |
| `avvisi.go` | Avvisi a 10 e 5 minuti e preavviso di 2 minuti; con test |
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
