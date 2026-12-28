# Changelog — eduwisp-family-desktop

## Non rilasciato / Unreleased

## 1.0.0 — 2026-12-28

- «Chiedi aiuto» nella finestra dell'icona (ADR-0043): «Sono in pericolo adesso» e «Qualcuno mi fa del male o mi prende in giro» avvisano solo i genitori; «Voglio parlare con qualcuno» mostra 19696 e 114 senza avvisare nessuno. Serve il server della famiglia con `telefono/aiuto`.

- **Filtro web: pubblicità e tracciamento** (ADR-0042). Categoria **silenziosa**: niente avviso al figlio e niente tentativi al server; se un sito è anche in un'altra categoria vale quella. L'app dichiara al server le `funzioni` che applica (`pubblicita`). / *Silent "ads and tracking" category.*

- **Filtro dei siti per età** (ADR-0042) su Windows, Linux e Mac: risolutore DNS nel servizio con le liste per categoria del server della famiglia, siti consentiti e bloccati dal genitore, ricerca sicura, DNS cifrato dei browser spento; avviso al figlio e «Chiedi» nella finestra di EduWISP; al server solo i siti bloccati; protezione `web_filter`. Provato dal vivo su Linux in uno spazio di rete separato (`ci/prova-filtro-linux.sh`); Windows e Mac compilati, non ancora provati su un computer vero. / *Age-based website filter on Windows, Linux and Mac.*

### 1.0.0-beta.1\n\n- Prima beta della piattaforma EduWISP. / *First platform beta.*

### 0.1.2-alpha.1

- **Linux** (Ubuntu e Debian con GNOME): servizio systemd, agente nella sessione, estensione di GNOME Shell con il tempo che resta in alto a destra e il pulsante per chiedere tempo in più, avvisi come notifiche, installazione con `sudo ./eduwisp-figlio-linux-amd64 installa`. Stesse regole e stessi aggiornamenti firmati di Windows. / *Linux support (Ubuntu/Debian GNOME).*
- Windows: nessun cambiamento visibile; il servizio è stato diviso in una parte comune e una propria di Windows. / *Windows: internal split, no visible change.*

### 0.1.1-alpha.2

- Preavviso di 2 minuti con un fumetto dell'icona prima che un programma a tempo si chiuda, che finisca il tempo di oggi o che inizi la notte; l'icona controlla ogni 5 secondi. L'icona che manca per pochi secondi (accesso, uscita, spegnimento, aggiornamento) non è più segnalata come protezione spenta. / *2-minute warning balloon before a program or the PC stops; brief agent absence is no longer reported.*

### 0.1.1-alpha.1

- Sorveglianza: se il servizio resta bloccato per 3 minuti riparte da solo e scrive nel registro dove si era fermato. / *Watchdog restarts a stuck service.*
- Canale tra finestra e servizio: la risposta non va più persa («risposta mancante: EOF»). Il canale si chiudeva due volte e veniva scollegato prima che la risposta fosse letta. / *Fixed lost replies on the named pipe.*
- Finestra del doppio clic: con la stessa versione già in uso non propone «Aggiorna». / *No update button for the version already in use.*
- Confronto delle versioni: «alpha.10» ora è più recente di «alpha.9» (come testo veniva prima). Per questo la numerazione passa a 0.1.1, che anche le versioni precedenti riconoscono come più recente. / *Numeric pre-release comparison; numbering moves to 0.1.1.*

### 0.1.0-alpha.9

- Diagnosi: gli errori di collegamento con il server vanno nel registro (prima erano ignorati in silenzio), ogni errore fatale vi finisce con il punto esatto, e la finestra del doppio clic mostra «Stato del servizio» (attivo, versione in uso, ultimo contatto con il server, ultimo errore). / *Diagnostics: server errors and crashes logged; service status shown in the double-click window.*

### 0.1.0-alpha.8

- L'eseguibile ha l'icona EduWISP, il nome e la versione nelle proprietà del file, e un manifesto (Windows 10+, nitido sugli schermi ad alta risoluzione). / *Executable icon, version info and manifest.*

### 0.1.0-alpha.7

- Corretto: la finestra dell'installatore restava vuota («127.0.0.1 ha rifiutato la connessione») perché l'installatore si chiudeva quando Edge passava la finestra a un altro suo processo; ora resta acceso finché la finestra è aperta. Stessa correzione per riconoscere la finestra dell'icona. / *Fixed: installer window was empty because Edge hands the window to another process.*

### 0.1.0-alpha.6

- Installatore con finestra: doppio clic su `eduwisp-figlio.exe`, codice di collegamento e «Installa» (conferma da amministratore solo in quel momento); se è già installato propone l'aggiornamento (con «Autorizza» e PIN nel Genitore) o la disinstallazione (con consenso). / *Double-click installer window: install, update (parent PIN) or uninstall (parent consent).*

### 0.1.0-alpha.5

- Aggiornamento a mano: `eduwisp-figlio aggiorna [FILE]` (o rilanciare l'installazione) non sostituisce nulla da solo; il servizio verifica la firma con le release pubblicate e il programma si installa solo dopo «Autorizza» nell'app Genitore, con PIN o impronta. / *Manual update: signature checked, installed only after parent authorization with PIN or fingerprint.*

### 0.1.0-alpha.4

- Corretto: gli aggiornamenti automatici non trovavano mai le nuove versioni (GitHub rispondeva 415 alla richiesta dell'elenco). Chi ha la alpha.1, 2 o 3 aggiorna una volta a mano. / *Fixed: automatic updates never found new versions (HTTP 415 from GitHub). Versions alpha.1–3 need one manual update.*
- Icona accanto all'orologio con il tempo che resta (avvisi a 10 e 5 minuti) e una finestra per chiedere al genitore minuti in più o lo sblocco di un programma, per esempio Steam. / *Tray icon with remaining time and a window to ask for extra minutes or to unlock a program.*

### 0.1.0-alpha.3

- Spegnimento del PC chiesto dal genitore: avviso a chi lo usa con l'ora e i minuti che mancano per salvare, di nuovo un minuto prima, poi spegnimento; alla riaccensione non si rispegne. / *Parent-requested shutdown with on-screen warnings to save work.*
- Avviso al genitore se chi usa il PC ha un account amministratore (protezione `standard_account`): un amministratore può creare account e aggirare il controllo. Il controllo vale per chiunque sia davanti al PC, qualsiasi account. / *Parent alert when the PC is used from an administrator account.*
- Programmi di sistema di Windows (cartella di sistema e nomi noti come `csrss.exe`) nascosti al genitore, non contati e mai chiusi: chiuderne alcuni fa ripartire il PC. / *Windows system programs hidden, not counted and never closed.*
- Versione alpha: controllo familiare sul computer Windows del figlio, con le stesse regole del telefono (ADR-0024). Servizio SYSTEM protetto (nemmeno un amministratore lo ferma o lo toglie senza il consenso del genitore), agente nella sessione, blocco delle app e della sessione, richiesta di tempo extra, disinstallazione solo con consenso. Un solo eseguibile Go, solo libreria standard. / *Alpha: family control on the child's Windows PC, protected SYSTEM service, uninstall only with parent consent.*
