// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP
//
// Icona di EduWISP nella barra dei menu di macOS (JavaScript per Automazione, osascript).
// Legge stato.json scritto dall'agente ogni 5 secondi; «Apri EduWISP» crea il file «apri».
// Uso: osascript -l JavaScript icona.js CARTELLA

ObjC.import('Cocoa');

function run(argv) {
    const dir = argv[0];
    const app = $.NSApplication.sharedApplication;
    app.setActivationPolicy(1 /* NSApplicationActivationPolicyAccessory */);

    const voce = $.NSStatusBar.systemStatusBar.statusItemWithLength(-1 /* NSVariableStatusItemLength */);
    const immagine = $.NSImage.alloc.initWithContentsOfFile(dir + '/icona.png');
    if (immagine && !immagine.isNil()) {
        immagine.setSize($.NSMakeSize(18, 18));
        voce.button.setImage(immagine);
        voce.button.setImagePosition(2 /* NSImageLeft */);
    }

    ObjC.registerSubclass({
        name: 'EduWISPIcona',
        methods: {
            'apri:': {
                types: ['void', ['id']],
                implementation: function (mittente) {
                    $.NSFileManager.defaultManager.createFileAtPathContentsAttributes(dir + '/apri', $.NSData.data, $());
                },
            },
            'aggiorna:': {
                types: ['void', ['id']],
                implementation: function (timer) { aggiorna(); },
            },
        },
    });
    const bersaglio = $.EduWISPIcona.alloc.init;

    function leggiStato() {
        const testo = $.NSString.stringWithContentsOfFileEncodingError(dir + '/stato.json', 4 /* NSUTF8StringEncoding */, $());
        if (!testo || testo.isNil()) return null;
        try { return JSON.parse(ObjC.unwrap(testo)); } catch (e) { return null; }
    }

    function riga(menu, testo) {
        const r = $.NSMenuItem.alloc.initWithTitleActionKeyEquivalent(testo, null, '');
        r.setEnabled(false);
        menu.addItem(r);
    }

    function aggiorna() {
        let s = leggiStato();
        const adesso = Math.floor(Date.now() / 1000);
        if (!s || adesso - (s.aggiornato || 0) > 30) {
            s = { etichetta: '!', titolo: 'EduWISP', righe: [], errore: "EduWISP non risponde: riprova tra poco." };
        }
        voce.button.setTitle(s.etichetta ? ' ' + s.etichetta : '');
        voce.button.setToolTip(s.titolo || 'EduWISP');
        const menu = $.NSMenu.alloc.init;
        menu.setAutoenablesItems(false);
        riga(menu, s.titolo || 'EduWISP');
        if (s.errore) riga(menu, s.errore);
        (s.righe || []).forEach(function (r) { riga(menu, r); });
        menu.addItem($.NSMenuItem.separatorItem);
        const apri = $.NSMenuItem.alloc.initWithTitleActionKeyEquivalent('Apri EduWISP · chiedi più tempo', 'apri:', '');
        apri.setTarget(bersaglio);
        apri.setEnabled(true);
        menu.addItem(apri);
        voce.setMenu(menu);
    }

    aggiorna();
    $.NSTimer.scheduledTimerWithTimeIntervalTargetSelectorUserInfoRepeats(5, bersaglio, 'aggiorna:', $(), true);
    app.run;
}
