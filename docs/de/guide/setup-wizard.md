---
title: Einrichtungsassistent
description: Wie der Dozzle-Einrichtungsassistent auf einer frischen Docker-Installation Login, Container-Aktionen, Shell-Zugriff, weitere Hosts, Dozzle Cloud und Auto-Update einrichtet.
sourceHash: ca87df47f5a4
---

# Einrichtungsassistent

<Badge type="warning" text="Docker Only" />

Eine frische Dozzle-Installation startet mit einem kurzen Einrichtungsassistenten. Er führt dich durch die wenigen Dinge, die die meisten direkt nach der Installation ändern: Login einschalten, Container-Aktionen und Shell-Zugriff erlauben, weitere Hosts hinzufügen und Dozzle Cloud verbinden. Alles, was er speichert, lässt sich auch über Flags oder Umgebungsvariablen setzen, der Assistent ist also optional. Alles davon gibt es auch in den Einstellungen: **Sicherheit** für Login, Aktionen und Shell, **Hosts**, **Aktualisierungen** und **Dozzle Cloud**. Der Assistent führt nur der Reihe nach durch dieselben Seiten.

Der Assistent erscheint nur bei einer frischen Installation im Server-Modus. Swarm- und Kubernetes-Deployments zeigen ihn nie. Dort zeigen die Einstellungen Login, Aktionen, Shell und Hosts schreibgeschützt an. Du kannst den Assistenten jederzeit unter **Einstellungen → Über** erneut starten.

Für kurzlebige Umgebungen, die oft neu erstellt und wieder abgebaut werden, setze `DOZZLE_DISABLE_SETUP_WIZARD=true`, damit sich der Assistent nie von selbst öffnet. Unter **Einstellungen → Über** lässt er sich weiterhin starten.

## <Icon icon="mdi:format-list-numbered" inline /> Schritte

### 1. Login

Der Login kommt zuerst, damit auf einer Instanz, die jeder erreichen kann, sonst nichts geändert werden kann.

Zuerst prüft der Assistent, ob `/data` auf einem Volume liegt. Einstellungen und Benutzer werden dort gespeichert, und ohne Volume wären sie beim nächsten Neuerstellen des Containers weg. Ist `/data` nicht persistent, zeigt der Assistent, wie du es einbindest, und wartet, bis du auf **Erneut prüfen** klickst.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_data:/data
    ports:
      - 8080:8080
volumes:
  dozzle_data:
```

Sobald `/data` persistent ist, wählst du eine von drei Optionen:

- **Dozzle-Konto** legt einen einzelnen Benutzer mit Benutzername, optionaler E-Mail und Passwort an. Dozzle schreibt `/data/users.yml` und setzt `authProvider: simple`. Unter [Einfache Authentifizierung](/de/guide/authentication/simple) erfährst du, wie du später weitere Benutzer oder Rollen hinzufügst.
- **Mein Proxy** ist für Authelia, Authentik, Cloudflare Access und Ähnliches. Dozzle vertraut dem Header `Remote-User`, veröffentliche also nur den Proxy und nie den Port von Dozzle selbst. Das setzt `authProvider: forward-proxy`. Siehe [Forward Proxy](/de/guide/authentication/forward-proxy).
- **OIDC** zeigt einen Link zur Anleitung für [OpenID Connect](/de/guide/authentication/oidc) und die Umgebungsvariablen, die du ergänzen musst. OIDC braucht ein Client-Secret, deshalb wird hier nichts geschrieben und du richtest es selbst ein.

Ist Dozzle nur in deinem eigenen Netzwerk erreichbar, überspringt **Ohne Anmeldung fortfahren** diesen Schritt.

Nachdem ein Konto oder Proxy gespeichert wurde, startet Dozzle sofort neu, damit der Login aktiv ist, bevor irgendetwas anderes geändert wird. Du landest auf der Login-Seite, und nach der Anmeldung macht der Assistent mit dem nächsten Schritt weiter. **Einstellungen → Sicherheit** bietet dieselbe Auswahl, solange kein Login eingerichtet ist, und zeigt danach den Anbieter.

### 2. Aktionen und Shell

Zwei Schalter legen fest, was Dozzle mit deinen Containern tun darf:

- **Starten, Stoppen und Neustarten** schaltet [Container-Aktionen](/de/guide/actions) ein (`enableActions`).
- **Shell** schaltet das [Anhängen und Ausführen von Befehlen](/de/guide/shell) in Containern ein (`enableShell`). Standardmäßig ist es aus. Shell-Zugriff auf einen Container ist oft so viel wert wie Zugriff auf den Host, schalte ihn also nur ein, wenn du ihn brauchst.

Ist eine Einstellung bereits über ein Flag oder eine Umgebungsvariable festgelegt, ist ihr Schalter schreibgeschützt und weist darauf hin. Wie der Login brauchen diese Schalter `/data` auf einem Volume und bleiben schreibgeschützt, bis es eingebunden ist. Dieselben Schalter findest du unter **Einstellungen → Sicherheit**, wo eine Änderung sofort gespeichert wird.

### 3. Hosts

Dozzle kann über [Agents](/de/guide/agent) auch Container anderer Rechner anzeigen. Dieser Schritt zeigt die Compose-Datei, die du auf dem anderen Rechner startest, und fragt dann nach der Adresse des Agents, etwa `10.0.0.5:7007`, und einem optionalen Namen. **Host hinzufügen** verbindet sich mit dem Agent, bevor etwas gespeichert wird, sodass eine falsche Adresse oder ein nicht passendes Zertifikat sofort auffällt. Sobald die Verbindung steht, erscheint der Host ohne Neustart in der Seitenleiste.

Agents aus `DOZZLE_REMOTE_AGENT` werden als gesperrt angezeigt und lassen sich nur in deiner Compose-Datei entfernen. Hier hinzugefügte Agents kannst du in derselben Liste wieder entfernen. **Nicht jetzt** überspringt den Schritt. Dieselbe Ansicht erreichst du später unter **Einstellungen → Hosts** und über **Host hinzufügen** am Ende der Host-Liste.

### 4. Dozzle Cloud

[Dozzle Cloud](/de/guide/dozzle-cloud) schickt Alerts, sobald etwas kaputtgeht, eine morgendliche Zusammenfassung dessen, was zu beheben ist, und bewahrt einen Verlauf, der Neustarts übersteht. **Dozzle Cloud verbinden** verknüpft diese Instanz, **Nicht jetzt** geht weiter. Dieser Schritt entfällt, wenn die Instanz bereits verknüpft ist oder du sie nicht verknüpfen darfst.

### 5. Automatische Updates {#auto-update}

Dozzle kann sich selbst und deine Container aktuell halten. Wähle **Aus**, **Täglich** oder **Wöchentlich** (wöchentlich läuft am Sonntag) und eine Uhrzeit. Die Uhrzeit gilt in der lokalen Zeit des Servers, Standard ist `03:00`. Zu dieser Zeit sucht Dozzle nach neueren Images und aktualisiert nur, was sich geändert hat, [sich selbst](#self-update) zuletzt.

**Welche Container** legt fest, was der Zeitplan sonst noch aktualisiert: **Nur Dozzle**, **Container mit Label** (Standard, also die mit dem Label `dev.dozzle.update=auto`) oder **Alles**. Siehe [Container automatisch aktualisieren](/de/guide/updates#auto-updating-containers).

Diese Einstellungen gelten sofort und brauchen keinen Neustart. Sie stehen auch unter **Einstellungen → Aktualisierungen**, neben **Jetzt aktualisieren** und der Liste der Container, die der Zeitplan aktualisiert. Dort wird eine Änderung sofort gespeichert.

Aktualisieren ist eine Aktion. Solange Aktionen aus sind, bleibt dieser Schritt deshalb in der Liste, ist aber ausgegraut und mit **Benötigt Aktionen** markiert. Schaltest du Aktionen in Schritt 2 ein, ist er sofort verfügbar. Kann sich diese Instanz aus einem anderen Grund nicht selbst aktualisieren (zum Beispiel, weil ein fester Versions-Tag läuft), nennt der Schritt den Grund. Der Zeitplan lässt sich trotzdem festlegen, und andere Container folgen ihm.

### 6. Neustart

Der letzte Schritt listet die Änderungen auf, die gespeichert, aber noch nicht aktiv sind. **Dozzle neu starten** startet den Container neu, wartet, bis er wieder da ist, und lädt die Seite neu. Steht nichts aus, meldet der Schritt nur, dass du fertig bist.

Kann sich Dozzle nicht selbst neu starten (zum Beispiel, wenn es seinen eigenen Container nicht findet), zeigt der Assistent stattdessen die Umgebungsvariablen, die du in deine Compose-Datei eintragen kannst. Die Einstellungen zeigen dasselbe auf jeder Seite, solange Änderungen warten: ein Hinweis, der sie zählt, mit **Dozzle neu starten** oder diesen Zeilen.

## <Icon icon="mdi:file-cog-outline" inline /> Wo Einstellungen gespeichert werden {#dozzle-yml}

Der Assistent speichert deine Auswahl in `/data/dozzle.yml`. Dozzle liest diese Datei einmal beim Start, deshalb brauchen Änderungen einen Neustart. Dozzle startet sich aus dem Assistenten heraus selbst neu, du musst das also nicht von Hand erledigen. Die Schlüssel für automatische Updates sind die Ausnahme: Dozzle liest sie jede Minute neu, deshalb gelten sie ohne Neustart. `remoteAgents` ist die andere Ausnahme: Hosts werden verbunden, sobald sie hinzugefügt sind.

```yaml [/data/dozzle.yml]
authProvider: simple
enableActions: true
enableShell: false
autoUpdate: weekly
autoUpdateTime: "03:00"
updateContainers: labelled
remoteAgents:
  - 10.0.0.5:7007|nas
privateAgents:
  - 10.0.0.5:7007|nas
```

| Schlüssel          | Werte                                                                                                                      | Entspricht                 |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| `authProvider`     | `none`, `simple`, `forward-proxy`                                                                                          | `DOZZLE_AUTH_PROVIDER`     |
| `enableActions`    | `true`, `false`                                                                                                            | `DOZZLE_ENABLE_ACTIONS`    |
| `enableShell`      | `true`, `false`                                                                                                            | `DOZZLE_ENABLE_SHELL`      |
| `autoUpdate`       | `off`, `daily`, `weekly`                                                                                                   | `DOZZLE_AUTO_UPDATE`       |
| `autoUpdateTime`   | `HH:MM`, lokale Zeit des Servers                                                                                           | `DOZZLE_AUTO_UPDATE_TIME`  |
| `updateContainers` | `off` (nur Dozzle), `labelled`, `all`. Welche Container der Zeitplan aktualisiert. Fehlt der Schlüssel, gilt `labelled`    | `DOZZLE_UPDATE_CONTAINERS` |
| `autoUpdateDelay`  | `0` bis `30`, in Tagen. Wie lange ein neueres Image wartet, bevor der Zeitplan es einspielt. Fehlt der Schlüssel, gilt `0` | `DOZZLE_AUTO_UPDATE_DELAY` |
| `remoteAgents`     | Liste von Agent-Adressen                                                                                                   | `DOZZLE_REMOTE_AGENT`      |
| `privateAgents`    | Agents aus `remoteAgents`, die das [private Zertifikat](/de/guide/agent#private-certificate) nutzen                        | keine                      |

Flags und Umgebungsvariablen haben immer Vorrang vor der Datei. Ist `DOZZLE_ENABLE_ACTIONS` gesetzt, wird der Wert in `dozzle.yml` ignoriert und der Assistent zeigt den Schalter als gesperrt an. Um eine Einstellung wieder über den Assistenten zu verwalten, entferne die Variable aus deiner Compose-Datei. `remoteAgents` verhält sich anders: Agents aus der Datei kommen zu denen aus `DOZZLE_REMOTE_AGENT` hinzu, statt von ihnen ersetzt zu werden.

## <Icon icon="mdi:update" inline /> So funktioniert das Selbst-Update {#self-update}

Dozzle aktualisiert sich über die `Update`-Aktion am eigenen Container oder nach dem Zeitplan für automatische Updates. Beides läuft gleich ab:

1. Dozzle zieht den Image-Tag, den es gerade ausführt. Zeigt der Tag noch auf das laufende Image, hört es hier auf und meldet, dass es aktuell ist.
2. Dozzle startet aus dem neuen Image einen kurzlebigen Hilfscontainer mit Zugriff auf denselben Docker-Socket. Wenige Sekunden später ist Dozzle weg.
3. Der Hilfscontainer benennt den alten Container um und legt unter dem ursprünglichen Namen einen Ersatz mit derselben Konfiguration, denselben Netzwerken und Volumes an. Erst dann stoppt er den alten Container und startet den Ersatz. Auch anonyme Volumes bleiben erhalten, die Daten in `/data` überstehen das Update also auch ohne benanntes Volume.
4. Der Hilfscontainer wartet, bis der Ersatz stabil läuft (und gesund ist, falls er einen Healthcheck hat). Klappt das, wird der alte Container entfernt und seine Volumes bleiben unangetastet, und das Image vor dem vorherigen wird wie nach jedem anderen Update [aufgeräumt](/de/guide/updates#cleaning-up-old-images). Klappt es nicht, wird der Ersatz entfernt und der alte Container zurückbenannt und wieder gestartet.

Mit `--rm` gestartete Container werden genauso aktualisiert. Der alte Container löscht sich beim Stoppen selbst, aber der Ersatz hält seine Volumes zu diesem Zeitpunkt schon, deshalb bleiben sie erhalten. Muss das Update zurückgerollt werden, legt der Hilfscontainer den alten Container aus seiner gespeicherten Konfiguration neu an.

Die Logs des Hilfscontainers sind die einzige Aufzeichnung eines Updates. Er entfernt sich am Ende selbst, um ein Update zu verfolgen, beobachte also den Container `dozzle-self-update-*`, solange er läuft.

Manche Setups lassen sich so nicht aktualisieren:

- **Aktionen müssen eingeschaltet sein.** Das Selbst-Update braucht `DOZZLE_ENABLE_ACTIONS`, und die `Update`-Aktion braucht bei aktivem Login die Rolle für Aktionen.
- **Im Server-Modus, auch als Swarm-Service.** Läuft Dozzle als Task eines Swarm-Service, gibt es keinen Hilfscontainer: Dozzle bittet den Swarm-Manager, den Service auf das neue Image umzustellen, und es gelten die Update- und Rollback-Einstellungen von Swarm. Dafür muss Dozzle auf einem Manager-Knoten laufen. Bei mehreren Replicas führt nur die erste den Zeitplan aus. Kubernetes und Dozzle-Agents aktualisieren sich nicht selbst.
- **Feste Versions-Tags werden nie aktualisiert.** `amir20/dozzle:v8.12.0` liefert beim Ziehen immer dasselbe Image, deshalb sind automatische Updates nicht verfügbar und ein manuelles Update meldet, dass alles aktuell ist. Nutze `latest` oder ändere den Tag selbst.

## <Icon icon="mdi:shield-lock-outline" inline /> Sicherheit

- **Der Login ist der erste Schritt.** Ein Neustart nach dem Speichern eines Kontos oder Proxys schaltet den Login ein, bevor irgendeine andere Einstellung geändert werden kann.
- **Nur ein angemeldeter Benutzer kann Aktionen, Shell und automatische Updates ändern, Hosts hinzufügen oder entfernen oder Dozzle neu starten.** Der Benutzer braucht alle Rollen. Die Einstellungen folgen denselben Regeln und sagen, warum ein Wert schreibgeschützt ist.
- **Ohne Login bekommt nur eine neue Installation ein Zeitfenster von 15 Minuten.** Ist `authProvider` auf `none` gesetzt, lassen sich diese Einstellungen nur innerhalb von 15 Minuten nach dem ersten Start einer neuen Installation ändern, also einer, deren `/data` leer war. Eine Installation, die schon Daten aus früheren Starts hat, bekommt das Zeitfenster nie, ein Neustart des Hosts oder ein Image-Update kann es also nicht öffnen. Außerhalb des Zeitfensters nutzt du Umgebungsvariablen oder schaltest den Login ein.
- **Routen werden weiterhin beim Start festgelegt.** Der Assistent schreibt nur in `dozzle.yml`. Die Endpunkte für Aktionen und Shell werden beim Start von Dozzle registriert, genau wie bei Umgebungsvariablen, also wird nichts aktiviert, bevor Dozzle neu startet.
