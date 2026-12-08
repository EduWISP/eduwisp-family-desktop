// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

// Estensione di GNOME Shell di EduWISP Controllo familiare.
// 1. Dice all'agente EduWISP quale finestra è in primo piano e da quanto il computer non si usa:
//    con Wayland solo GNOME Shell lo sa. Il metodo D-Bus restituisce solo il processo, i
//    millisecondi di inattività e il titolo della finestra in primo piano.
// 2. Mostra nella barra in alto il tempo che resta, con un menu e il pulsante per aprire la
//    finestra di EduWISP (dove si chiede tempo in più). È sempre visibile: niente di nascosto.
// I dati li scrive l'agente in $XDG_RUNTIME_DIR/eduwisp-figlio/stato.json; l'estensione non
// parla con la rete né con il servizio.

import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import St from 'gi://St';
import Clutter from 'gi://Clutter';

import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';
import * as PopupMenu from 'resource:///org/gnome/shell/ui/popupMenu.js';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const INTERFACCIA = `<node>
  <interface name="org.eduwisp.Figlio">
    <method name="Stato">
      <arg type="u" direction="out" name="pid"/>
      <arg type="u" direction="out" name="inattivo_ms"/>
      <arg type="s" direction="out" name="titolo"/>
    </method>
  </interface>
</node>`;

const decoder = new TextDecoder();

export default class EduWISPFiglio extends Extension {
    enable() {
        this._cartella = GLib.build_filenamev([GLib.get_user_runtime_dir(), 'eduwisp-figlio']);
        this._dbus = Gio.DBusExportedObject.wrapJSObject(INTERFACCIA, this);
        this._dbus.export(Gio.DBus.session, '/org/eduwisp/Figlio');

        this._pulsante = new PanelMenu.Button(0.0, 'EduWISP', false);
        const riga = new St.BoxLayout({style_class: 'panel-status-menu-box'});
        riga.add_child(new St.Icon({
            gicon: Gio.icon_new_for_string(GLib.build_filenamev([this.path, 'icona.png'])),
            style_class: 'system-status-icon',
        }));
        this._etichetta = new St.Label({text: '', y_align: Clutter.ActorAlign.CENTER});
        riga.add_child(this._etichetta);
        this._pulsante.add_child(riga);

        this._titolo = new PopupMenu.PopupMenuItem('EduWISP', {reactive: false});
        this._titolo.label.style = 'font-weight: bold;';
        this._pulsante.menu.addMenuItem(this._titolo);
        this._righe = new PopupMenu.PopupMenuSection();
        this._pulsante.menu.addMenuItem(this._righe);
        this._pulsante.menu.addMenuItem(new PopupMenu.PopupSeparatorMenuItem());
        const apri = new PopupMenu.PopupMenuItem('Apri EduWISP · chiedi più tempo');
        apri.connect('activate', () => this._apri());
        this._pulsante.menu.addMenuItem(apri);

        Main.panel.addToStatusArea('eduwisp-figlio', this._pulsante);
        this._aggiorna();
        this._timer = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, 5, () => {
            this._aggiorna();
            return GLib.SOURCE_CONTINUE;
        });
    }

    disable() {
        if (this._timer) {
            GLib.source_remove(this._timer);
            this._timer = null;
        }
        this._dbus?.unexport();
        this._dbus = null;
        this._pulsante?.destroy();
        this._pulsante = null;
        this._etichetta = null;
        this._titolo = null;
        this._righe = null;
    }

    // Metodo D-Bus org.eduwisp.Figlio.Stato.
    Stato() {
        const finestra = global.display.focus_window;
        let pid = finestra ? finestra.get_pid() : 0;
        if (!(pid > 0))
            pid = 0;
        let inattivo = 0;
        try {
            inattivo = global.backend.get_core_idle_monitor().get_idletime();
        } catch (e) {
            inattivo = 0;
        }
        const titolo = finestra ? (finestra.get_title() ?? '') : '';
        return [pid, Math.min(inattivo, 0xFFFFFFFF), titolo];
    }

    _aggiorna() {
        let stato = null;
        try {
            const [ok, dati] = GLib.file_get_contents(GLib.build_filenamev([this._cartella, 'stato.json']));
            if (ok)
                stato = JSON.parse(decoder.decode(dati));
        } catch (e) {
            stato = null;
        }
        const vecchio = !stato || (Date.now() / 1000 - stato.aggiornato) > 30;
        if (vecchio) {
            this._etichetta.text = '!';
            this._titolo.label.text = 'EduWISP non risponde';
        } else {
            this._etichetta.text = stato.etichetta ? ` ${stato.etichetta}` : '';
            this._titolo.label.text = stato.errore || stato.titolo || 'EduWISP';
        }
        this._righe.removeAll();
        for (const testo of (vecchio ? [] : stato.righe ?? []))
            this._righe.addMenuItem(new PopupMenu.PopupMenuItem(testo, {reactive: false}));
    }

    // L'agente apre la finestra quando trova il file «apri».
    _apri() {
        try {
            GLib.mkdir_with_parents(this._cartella, 0o700);
            GLib.file_set_contents(GLib.build_filenamev([this._cartella, 'apri']), '1');
        } catch (e) {
            logError(e, 'EduWISP: finestra non aperta');
        }
    }
}
