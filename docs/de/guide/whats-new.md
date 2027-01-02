---
title: Was in v12 kommt
description: Dozzle v12 gibt jeder App eine Seite und ein Log, die über Updates hinweg gleich bleiben, und zeigt zuerst die Apps, die Aufmerksamkeit brauchen.
sourceHash: 489f3df53736
---

# <Icon icon="mdi:party-popper" inline /> Was in v12 kommt

v12 ist um deine Apps herum gebaut statt um ihre Container. Eine App ist ein Compose-Service, ein Swarm-Service, ein Kubernetes-Workload oder ein einzeln gestarteter Container. Sie hat eine Zeile, eine Seite und ein Log, und die bleiben gleich, wenn ein Update oder ein Redeploy den Container ersetzt.

## Eine Seite und ein Log pro App

- **Die Seite läuft über ein Update hinweg weiter.** Wird ein Container ersetzt, bleibt die Seite der App offen, und die Zeilen des neuen Containers folgen auf die des alten. Eine Zeile im Log markiert die Stelle: das Update mit seinen Versionen oder **Container ersetzt** mit der Angabe, wie der alte geendet hat.
- **Kopien zusammen.** Ein Service mit drei Kopien ist eine Zeile mit ×3 und ein Log mit den Zeilen aller drei. Im Menü am Namen blendest du Kopien aus, zeigst nur eine an oder startest eine neu.
- **Ein Link, der hält.** Die Adresse nennt die App, zum Beispiel `/app/<host>/<project>/<service>`, und keine Container-ID. Sie funktioniert auch nach dem nächsten Redeploy.

Docker löscht das Log eines Containers zusammen mit dem Container. Um in bereits gelöschte Container zurückzuscrollen, brauchst du [Dozzle Cloud](/de/guide/dozzle-cloud), das ihre Zeilen aufbewahrt.

## Den richtigen Moment finden

- **Log-Volumen.** Ein Streifen über dem Log zeigt, wann wie viel geloggt wurde, mit Fehlern in Rot und einer Markierung für jedes Update. Klick oder zieh, um zu dieser Zeit zu springen. Ausblenden kannst du ihn unter **⋮ > Anzeige > Log-Volumen**.
- **Zu Zeitpunkt springen.** Wähle **Zu Zeitpunkt springen** im Zeitmenü und gib Tag und Uhrzeit ein.
- **Start des Containers.** Im selben Menü geht **Start des Containers** zur ersten Zeile des Containers, den du gerade liest, und danach zu dem davor. Weiter zurück führt **Letzter Start** wieder zum neuesten.
- **Neu seit dem letzten Besuch.** Warst du eine Stunde oder länger weg, zeigt eine Zeile im Log, wo du aufgehört hast, und ein Button oben bringt dich dorthin.
- **In diesem Log finden.** Die Lupe oben am Log öffnet die Suche. In der Befehlspalette (⌘K oder Strg+K) gibst du ein Wort ein und wählst **in diesem Log finden**.

## Die Startseite beginnt mit dem Wichtigen

- **Braucht Aufmerksamkeit** listet Apps, die ungesund sind, ständig neu starten oder mit einem Fehler beendet wurden, und fast volle Datenträger.
- **Ausstehende Updates** listet Apps mit einem neueren Image. Sind [Aktionen](/de/guide/actions) eingeschaltet, aktualisierst du dort eine oder alle.
- **Apps** hat eine Zeile pro App statt einer pro Container.

Ist Dozzle Cloud verbunden, zeigt **Braucht Aufmerksamkeit** auch, was es in deinen Logs gefunden hat, und jede App bekommt eine Speicherkurve der letzten 24 Stunden.

## Überall sonst

- **Seitenleiste und Suche nach App.** Beide zeigen jede App einmal, egal wie viele Kopien sie hat. Angeheftet wird die App.
- **Alarme, die der App folgen.** Über **⋮ > Über … benachrichtigen** richtest du Alarme für einen Absturz, eine fehlgeschlagene Zustandsprüfung oder einen Fehler im Log ein. Sie gelten für jede Kopie und funktionieren auch nach einem Update. Siehe [Alarme](/de/guide/alerts-and-webhooks#alert-for-one-app).
- **Stacks, Gruppen, Namespaces und Hosts** öffnen sich in derselben Log-Ansicht, mit Log-Volumen, Zeitsprung und Suche.
- **Einrichtung auf einem Bildschirm.** Siehe [Einrichtungsassistent](/de/guide/setup-wizard).

## Auf v12 aktualisieren

Es gibt nichts zu migrieren. Einstellungen, angeheftete Apps, Benutzer und Alarmregeln in `/data` bleiben erhalten, und keine Umgebungsvariable und kein Label hat sich geändert.

**Alte Links funktionieren weiter:**

- `/container/<id>` öffnet die Seite der App. Hat die App mehrere Kopien, öffnet sich diese eine Kopie.
- `/container/<id>/time/<datetime>` öffnet die Seite der App zu dieser Zeit.
- `/service/<name>` und `/owner/<name>` öffnen die App. Passt der Name auf mehrere Apps, werden alle angezeigt.
- `/show?name=<name>` öffnet die App und nimmt jetzt auch den Namen eines Compose-Service an.
- `/stack/`, `/group/`, `/namespace/`, `/host/`, `/host-group/` und `/merged/` haben sich nicht geändert.

Dozzle merkt sich in `/data/app-links.json`, welcher Container zu welcher App gehörte. Ein Link zu einem inzwischen ersetzten Container öffnet deshalb weiterhin die App. Liegt `/data` nicht auf einem Volume, funktionieren diese Links nicht mehr, sobald Dozzle neu erstellt wird. Links zu Containern, die schon vor dem Upgrade weg waren, lassen sich keiner App zuordnen.

**Was dich überraschen könnte:**

- **Das ⋮-Menü wirkt auf jede Kopie.** Auf der Seite einer App mit mehreren Kopien gelten Stoppen und Neustarten für alle. Für eine einzelne Kopie nimmst du das Menü am Namen.
- **Neu erstellten Containern folgen** gibt es in den Einstellungen nicht mehr. Die Seite folgt immer der App.
- **Laufende Container** in der Seitenleiste heißt jetzt **Apps**.
- **Der Update-Hinweis ist umgezogen**, vom Punkt am ⋮-Menü zu einem Button neben der Version oben auf der Seite.
- **Agents aus v11 funktionieren weiter.** Aktualisiere sie trotzdem: Ein älterer Agent meldet eventuell nicht, wie ein gestoppter Container geendet hat.

## Neu in v11.6

Das Wichtigste in v11.6 ist, was passiert, nachdem ein Container weg ist. Ein entfernter Container bleibt jetzt in der Seitenleiste, und wenn Dozzle Cloud seine Zeilen hat, kannst du seine Logs weiterhin lesen. Außerdem gibt es Dozzle Cloud für iPhone und iPad jetzt im App Store.

### Entfernte Container behalten ihre Logs

Bisher nahm `docker rm` oder ein Redeploy die Logs eines Containers mit. Der Absturz, den du dir ansehen wolltest, war weg, bis du Dozzle geöffnet hast.

- **Entfernte Container bleiben in der Seitenleiste.** Mit **Zeige gestoppte Container** erscheint ein Container, der in den letzten 24 Stunden entfernt wurde, als gedämpfte Zeile in seiner Gruppe (Compose-Projekt, Stack, Namespace), mit seinem App-Icon und einem Papierkorb-Badge. Fahr mit der Maus darüber, um zu sehen, wann er entfernt wurde. Der Filter der Seitenleiste findet sie ebenfalls.
- **Öffne einen und lies seine Logs.** Ist Dozzle Cloud verbunden, öffnet die Zeile die gespeicherten Logs des Containers, schreibgeschützt, unter derselben URL, die der Container hatte. Ein Link, den dir jemand geschickt hat, bevor der Container entfernt wurde, funktioniert weiterhin. Die Titelleiste sagt, wie er geendet hat: den Exit-Code, oder dass ihm der Speicher ausging. Scroll nach oben für ältere Zeilen, zurück bis zum Anfang dessen, was Cloud aufbewahrt hat.
- **Herunterladen und kopieren.** Das Menü hat Herunterladen, Logs kopieren und Permanentlink kopieren, für bis zu 20.000 Zeilen.
- **Es übersteht einen Neustart.** Nach einem Neustart fragt Dozzle bei Cloud nach, welche Container gespeicherte Logs haben, und listet die auf, die weg sind, auch Container, die entfernt wurden, während Dozzle nicht lief.
- **Redeploys hinterlassen keine Geister.** Kommt derselbe Service oder Compose-Container zurück, verschwindet die Zeile des entfernten Containers, und der Link führt zum neuen.
- **Von der Suche zum Kontext.** Ein Treffer der Cloud-Suche in einem entfernten Container hat **Im Kontext anzeigen**, das seine Logs an genau dieser Zeile öffnet.

Ohne Cloud erscheint ein entfernter Container trotzdem in der Seitenleiste, samt der Angabe, wie er geendet hat, und seine Seite sagt das in einer Zeile. Logs werden für Container aufbewahrt, die an Cloud streamen, und das sind standardmäßig alle. Ein Container mit dem Label `dev.dozzle.cloud.min_level=disabled` sendet nichts, also gibt es für ihn nichts anzuzeigen. Siehe [Deine Daten](/de/guide/dozzle-cloud/your-data) und [Instanz verbinden](/de/guide/dozzle-cloud/connecting).

**Zeige gestoppte Container** gilt jetzt auch in Swarm-Stacks, Services und Gruppen, gestoppte Tasks erscheinen dort also, wenn es eingeschaltet ist.

### Dozzle Cloud für iPhone, jetzt im App Store

Die App gibt es im App Store für iPhone und iPad. Öffne [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) auf deinem iPhone, und die Seite bringt dich direkt dorthin. Sie ist mit jedem Dozzle-Cloud-Konto kostenlos.

- **Push-Alarme, auf die du reagieren kannst.** Drück lange auf einen Alarm, um den Container mit **Restart** neu zu starten oder diese Art von Alarm mit **Mute** stummzuschalten, ohne die App zu öffnen.
- **Live-Logs** für jeden Container, wobei ältere gespeicherte Zeilen nachladen, während du nach oben scrollst.
- **Findings, Alarme und Updates**, inklusive **Roll Back** für ein Update, das schiefgegangen ist.
- **Frag Dozzle Cloud** von überall nach deinen Containern, mit Diagrammen in den Antworten.
- **Ein Widget für den Home-Bildschirm** mit deinen offenen Findings, Anmeldung mit Apple, iPad-Unterstützung und die App in sieben Sprachen.

Die Einrichtung steht unter [iPhone-App](/de/guide/dozzle-cloud/channels#iphone-app-beta).

### Logs

- **Lesbarer Zeilenstil.** Schalte **Einstellungen > Logs > Zeilenstil > Lesbar** ein, und eine JSON-Zeile beginnt mit ihrer Nachricht in Fett und ihrem Fehler in Rot. Eine Anfrage liest sich als `POST /api/orders 201 35ms`, mit eingefärbtem Status. Alle anderen Felder folgen in ihrer ursprünglichen Reihenfolge. Reine Textzeilen bleiben unverändert.
- **Wiederholte Zeilen zusammenfassen.** Mit **Wiederholte Zeilen zusammenfassen** erscheinen aufeinanderfolgende Zeilen desselben Containers, die dasselbe sagen, nur einmal mit ×N. Klick auf ×N, um die Folge aufzuklappen.
- Die eigenen Felder `level` und `time` einer JSON-Zeile werden gedämpft, da die Zeile beides bereits anzeigt.
- Numerische Monolog-Level werden erkannt.
- Beim Zurückscrollen durch lange Verläufe bleibt deine Position erhalten, und ältere Zeilen laden weiter nach, zusammengefasst oder nicht.

### Überall sonst

- **Die Seitenleiste filtern.** Die Lupe im Kopf der Seitenleiste filtert Container, Services und Namespaces direkt an Ort und Stelle. Eine passende Gruppe behält alle ihre Container.
- **Einen Swarm-Service skalieren**, direkt aus seiner zusammengeführten Ansicht: **⋮ > Service skalieren** setzt die Anzahl der Replikas, wie `docker service scale`. Das funktioniert von jedem Node aus, solange Dozzle auf mindestens einem Manager läuft.
- **Eine Icon-Leiste auf dem Desktop.** Neuigkeiten, Benachrichtigungsregeln, Einstellungen und dein Konto sind in die rechte Leiste gewandert, Log-Ansichten erreichen sie also mit einem Klick.
- **OIDC überspringt die Anmeldeseite** und geht direkt zu deinem Anbieter. `/login?direct=1` erreicht die Seite weiterhin.
- Der Chat-Bereich von Dozzle Cloud zeichnet Diagramme für Netzwerkverkehr und Host-Auslastung.
- Tastenkürzel-Hinweise zeigen Ctrl statt ⌘, wenn du nicht an einem Mac bist.
- Hover-Menüs bleiben auf Touchscreens nach einem Tippen offen.
- Übersetzung auf Hindi und weitere App-Icons.

### Fehlerbehebungen und Härtung

- Beim Speichern der Benachrichtigungseinstellungen gehen keine Regeln oder Webhooks mehr verloren, und ein Webhook, der die Validierung nicht besteht, wird behalten statt verworfen.
- Agent-Streams öffnen sich wieder, nachdem sie abgebrochen sind, und Swarm entfernt Peers, die den Service verlassen haben.
- Statistiken, Container-Listen und das Senden von Benachrichtigungen bleiben unter Last begrenzt.
- Schreibende Routen verlangen JSON, `pprof` liegt hinter der Anmeldung, und der Webhook-Schutz blockiert mehr interne Adressbereiche.
- Podman: Ein `--cpus`-Limit und das SELinux-Level überstehen ein Update, und Container in einem Pod werden nicht aktualisiert.

### Aktualisieren

- **Ohne Authentifizierung auf einer öffentlichen Domain gibt es keine Shell mehr.** Ohne Authentifizierungsanbieter antworten Attach und Exec jetzt nur noch unter einer IP, `localhost`, einem einteiligen Namen (`nas`) oder einem Namen unter `.local`, `.lan`, `.home.arpa`, `.internal` oder `.localhost`. Eine Installation, die etwa unter `logs.example.com` erreichbar ist und deren Authentifizierung nur am Reverse Proxy passiert, braucht Dozzles eigene [Authentifizierung](/de/guide/authentication), um die Shell zurückzubekommen. Siehe [Sicherheit](/de/guide/shell#sicherheit).
- **Skripte, die per POST an Dozzle senden, brauchen einen JSON-Header.** Ein einfaches `curl -X POST` an eine Aktionsroute bekommt jetzt 415. Ergänze `-H 'Content-Type: application/json'`. Ein Browser-Tab, der über das Upgrade hinweg offen war, muss neu geladen werden, bevor seine Aktionsknöpfe funktionieren.
- **OIDC geht direkt zum Anbieter.** Nutze `/login?direct=1`, wenn du die Anmeldeseite selbst brauchst.
- Mit `--base` wandert der Debug-Profiler von `/debug/pprof` nach `<base>/debug/pprof`.
