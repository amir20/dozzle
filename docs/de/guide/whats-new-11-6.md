---
title: Neu in v11.6
description: Dozzle v11.6 behält entfernte Container in der Seitenleiste und öffnet ihre Logs aus Dozzle Cloud, die iPhone-App von Dozzle Cloud ist als öffentliche Beta verfügbar, und Log-Zeilen bekommen einen lesbaren Stil und Zusammenfassen.
sourceHash: 76af35cd7df9
---

# <Icon icon="mdi:party-popper" inline /> Neu in v11.6

Das Wichtigste in v11.6 ist, was passiert, nachdem ein Container weg ist. Ein entfernter Container bleibt jetzt in der Seitenleiste, und wenn Dozzle Cloud seine Zeilen hat, kannst du seine Logs weiterhin lesen. Außerdem steht Dozzle Cloud für iPhone jetzt allen offen, als öffentliche Beta.

## Entfernte Container behalten ihre Logs

Bisher nahm `docker rm` oder ein Redeploy die Logs eines Containers mit. Der Absturz, den du dir ansehen wolltest, war weg, bis du Dozzle geöffnet hast.

- **Entfernte Container bleiben in der Seitenleiste.** Mit **Zeige alle Container** erscheint ein Container, der in den letzten 24 Stunden entfernt wurde, als gedämpfte Zeile in seiner Gruppe (Compose-Projekt, Stack, Namespace), mit seinem App-Icon und einem Papierkorb-Badge. Fahr mit der Maus darüber, um zu sehen, wann er entfernt wurde. Der Filter der Seitenleiste findet sie ebenfalls.
- **Öffne einen und lies seine Logs.** Ist Dozzle Cloud verbunden, öffnet die Zeile die gespeicherten Logs des Containers, schreibgeschützt, unter derselben URL, die der Container hatte. Ein Link, den dir jemand geschickt hat, bevor der Container entfernt wurde, funktioniert weiterhin. Die Titelleiste sagt, wie er geendet hat: den Exit-Code, oder dass ihm der Speicher ausging. Scroll nach oben für ältere Zeilen, zurück bis zum Anfang dessen, was Cloud aufbewahrt hat.
- **Herunterladen und kopieren.** Das Menü hat Herunterladen, Logs kopieren und Permanentlink kopieren, für bis zu 20.000 Zeilen.
- **Es übersteht einen Neustart.** Nach einem Neustart fragt Dozzle bei Cloud nach, welche Container gespeicherte Logs haben, und listet die auf, die weg sind, auch Container, die entfernt wurden, während Dozzle nicht lief.
- **Redeploys hinterlassen keine Geister.** Kommt derselbe Service oder Compose-Container zurück, verschwindet die Zeile des entfernten Containers, und der Link führt zum neuen.
- **Von der Suche zum Kontext.** Ein Treffer der Cloud-Suche in einem entfernten Container hat **Im Kontext anzeigen**, das seine Logs an genau dieser Zeile öffnet.

Ohne Cloud erscheint ein entfernter Container trotzdem in der Seitenleiste, samt der Angabe, wie er geendet hat, und seine Seite sagt das in einer Zeile. Logs werden für Container aufbewahrt, die an Cloud streamen, und das sind standardmäßig alle. Ein Container mit dem Label `dev.dozzle.cloud.min_level=disabled` sendet nichts, also gibt es für ihn nichts anzuzeigen. Siehe [Deine Daten](/de/guide/dozzle-cloud/your-data) und [Instanz verbinden](/de/guide/dozzle-cloud/connecting).

**Zeige alle Container** gilt jetzt auch in Swarm-Stacks, Services und Gruppen, gestoppte Tasks erscheinen dort also, wenn es eingeschaltet ist.

## Dozzle Cloud für iPhone, jetzt als öffentliche Beta

Die iPhone-App steht über TestFlight allen offen, ohne Warteliste. Öffne [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) auf deinem iPhone, und die Seite bringt dich direkt zu TestFlight. Sie ist mit jedem Dozzle-Cloud-Konto kostenlos.

- **Push-Alarme, auf die du reagieren kannst.** Drück lange auf einen Alarm, um den Container mit **Restart** neu zu starten oder diese Art von Alarm mit **Mute** stummzuschalten, ohne die App zu öffnen.
- **Live-Logs** für jeden Container, wobei ältere gespeicherte Zeilen nachladen, während du nach oben scrollst.
- **Findings, Alarme und Updates**, inklusive **Roll Back** für ein Update, das schiefgegangen ist.
- **Frag Dozzle Cloud** von überall nach deinen Containern, mit Diagrammen in den Antworten.
- **Ein Widget für den Home-Bildschirm** mit deinen offenen Findings, Anmeldung mit Apple, iPad-Unterstützung und die App in sieben Sprachen.

Die Einrichtung steht unter [iPhone-App](/de/guide/dozzle-cloud/channels#iphone-app-beta).

## Logs

- **Lesbarer Zeilenstil.** Schalte **Einstellungen > Logs > Zeilenstil > Lesbar** ein, und eine JSON-Zeile beginnt mit ihrer Nachricht in Fett und ihrem Fehler in Rot. Eine Anfrage liest sich als `POST /api/orders 201 35ms`, mit eingefärbtem Status. Alle anderen Felder folgen in ihrer ursprünglichen Reihenfolge. Reine Textzeilen bleiben unverändert.
- **Wiederholte Zeilen zusammenfassen.** Mit **Wiederholte Zeilen zusammenfassen** erscheinen aufeinanderfolgende Zeilen desselben Containers, die dasselbe sagen, nur einmal mit ×N. Klick auf ×N, um die Folge aufzuklappen.
- Die eigenen Felder `level` und `time` einer JSON-Zeile werden gedämpft, da die Zeile beides bereits anzeigt.
- Numerische Monolog-Level werden erkannt.
- Beim Zurückscrollen durch lange Verläufe bleibt deine Position erhalten, und ältere Zeilen laden weiter nach, zusammengefasst oder nicht.

## Überall sonst

- **Die Seitenleiste filtern.** Die Lupe im Kopf der Seitenleiste filtert Container, Services und Namespaces direkt an Ort und Stelle. Eine passende Gruppe behält alle ihre Container.
- **Einen Swarm-Service skalieren**, direkt aus seiner zusammengeführten Ansicht: **⋮ > Service skalieren** setzt die Anzahl der Replikas, wie `docker service scale`. Das funktioniert von jedem Node aus, solange Dozzle auf mindestens einem Manager läuft.
- **Eine Icon-Leiste auf dem Desktop.** Neuigkeiten, Benachrichtigungsregeln, Einstellungen und dein Konto sind in die rechte Leiste gewandert, Log-Ansichten erreichen sie also mit einem Klick.
- **OIDC überspringt die Anmeldeseite** und geht direkt zu deinem Anbieter. `/login?direct=1` erreicht die Seite weiterhin.
- Der Chat-Bereich von Dozzle Cloud zeichnet Diagramme für Netzwerkverkehr und Host-Auslastung.
- Tastenkürzel-Hinweise zeigen Ctrl statt ⌘, wenn du nicht an einem Mac bist.
- Hover-Menüs bleiben auf Touchscreens nach einem Tippen offen.
- Übersetzung auf Hindi und weitere App-Icons.

## Fehlerbehebungen und Härtung

- Beim Speichern der Benachrichtigungseinstellungen gehen keine Regeln oder Webhooks mehr verloren, und ein Webhook, der die Validierung nicht besteht, wird behalten statt verworfen.
- Agent-Streams öffnen sich wieder, nachdem sie abgebrochen sind, und Swarm entfernt Peers, die den Service verlassen haben.
- Statistiken, Container-Listen und das Senden von Benachrichtigungen bleiben unter Last begrenzt.
- Schreibende Routen verlangen JSON, `pprof` liegt hinter der Anmeldung, und der Webhook-Schutz blockiert mehr interne Adressbereiche.
- Podman: Ein `--cpus`-Limit und das SELinux-Level überstehen ein Update, und Container in einem Pod werden nicht aktualisiert.

## Aktualisieren

- **Ohne Authentifizierung auf einer öffentlichen Domain gibt es keine Shell mehr.** Ohne Authentifizierungsanbieter antworten Attach und Exec jetzt nur noch unter einer IP, `localhost`, einem einteiligen Namen (`nas`) oder einem Namen unter `.local`, `.lan`, `.home.arpa`, `.internal` oder `.localhost`. Eine Installation, die etwa unter `logs.example.com` erreichbar ist und deren Authentifizierung nur am Reverse Proxy passiert, braucht Dozzles eigene [Authentifizierung](/de/guide/authentication), um die Shell zurückzubekommen. Siehe [Sicherheit](/de/guide/shell#sicherheit).
- **Skripte, die per POST an Dozzle senden, brauchen einen JSON-Header.** Ein einfaches `curl -X POST` an eine Aktionsroute bekommt jetzt 415. Ergänze `-H 'Content-Type: application/json'`. Ein Browser-Tab, der über das Upgrade hinweg offen war, muss neu geladen werden, bevor seine Aktionsknöpfe funktionieren.
- **OIDC geht direkt zum Anbieter.** Nutze `/login?direct=1`, wenn du die Anmeldeseite selbst brauchst.
- Mit `--base` wandert der Debug-Profiler von `/debug/pprof` nach `<base>/debug/pprof`.
