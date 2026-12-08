// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP
//
// Finestra di EduWISP su macOS: la pagina locale dell'agente in una finestra con WebKit
// (JavaScript per Automazione, osascript). Si chiude con la finestra.
// Uso: osascript -l JavaScript finestra.js URL

ObjC.import('Cocoa');
ObjC.import('WebKit');

function run(argv) {
    const app = $.NSApplication.sharedApplication;
    app.setActivationPolicy(0 /* NSApplicationActivationPolicyRegular */);

    const area = $.NSMakeRect(0, 0, 440, 780);
    const stile = 1 | 2 | 4 | 8; // titolo, chiudi, riduci, ridimensiona
    const finestra = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer(area, stile, 2 /* NSBackingStoreBuffered */, false);
    finestra.setTitle('EduWISP');
    finestra.setReleasedWhenClosed(false);

    const pagina = $.WKWebView.alloc.initWithFrameConfiguration(area, $.WKWebViewConfiguration.alloc.init);
    pagina.loadRequest($.NSURLRequest.requestWithURL($.NSURL.URLWithString(argv[0])));
    finestra.setContentView(pagina);

    ObjC.registerSubclass({
        name: 'EduWISPFinestra',
        protocols: ['NSWindowDelegate'],
        methods: {
            'windowWillClose:': {
                types: ['void', ['id']],
                implementation: function (avviso) { $.NSApplication.sharedApplication.terminate($()); },
            },
        },
    });
    finestra.setDelegate($.EduWISPFinestra.alloc.init);

    finestra.center;
    finestra.makeKeyAndOrderFront($());
    app.activateIgnoringOtherApps(true);
    app.run;
}
