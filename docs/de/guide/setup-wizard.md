---
title: Einrichtungsassistent
description: Wie der Dozzle-Einrichtungsassistent auf einer frischen Docker-Installation Login und Container-Aktionen einschaltet und Dozzle Cloud verbindet.
sourceHash: bd90f1a9b66d
---

# Einrichtungsassistent

<Badge type="warning" text="Docker Only" />

Eine frische Dozzle-Installation startet mit einem kurzen Einrichtungsassistenten: eine Seite mit den wenigen Dingen, die die meisten direkt nach der Installation ändern. Er kann einen Login verlangen, Container-Aktionen erlauben und Dozzle Cloud verbinden. Alles, was er speichert, lässt sich auch über Flags oder Umgebungsvariablen setzen, der Assistent ist also optional. Alles davon gibt es auch in den Einstellungen: **Sicherheit** für Login und Aktionen sowie **Dozzle Cloud**.

Der Assistent erscheint nur bei einer frischen Installation im Server-Modus. Swarm- und Kubernetes-Deployments zeigen ihn nie. Dort zeigen die Einstellungen Login, Aktionen, Shell und Hosts schreibgeschützt an. Du kannst den Assistenten jederzeit unter **Einstellungen → Über** erneut starten.

Für kurzlebige Umgebungen, die oft neu erstellt und wieder abgebaut werden, setze `DOZZLE_DISABLE_SETUP_WIZARD=true`, damit sich der Assistent nie von selbst öffnet. Unter **Einstellungen → Über** lässt er sich weiterhin starten.

## <Icon icon="mdi:format-list-checks" inline /> Was er fragt

- **Anmeldung verlangen** legt einen einzelnen Benutzer mit Benutzername und Passwort an. Dozzle schreibt `/data/users.yml` und setzt `authProvider: simple`. Unter [Einfache Authentifizierung](/de/guide/authentication/simple) erfährst du, wie du später weitere Benutzer oder Rollen hinzufügst. Für einen Proxy wie Authelia oder Cloudflare Access oder für OpenID Connect folge stattdessen der [Anleitung zur Authentifizierung](/de/guide/authentication).
- **Container starten, stoppen und neu starten** schaltet [Container-Aktionen](/de/guide/actions) ein (`enableActions`).
- **Dozzle Cloud** verknüpft diese Instanz mit [Dozzle Cloud](/de/guide/dozzle-cloud). **Verbinden** speichert zuerst deine Auswahl, und der Assistent ist wieder da, wenn du zurückkommst. Du siehst das nur, wenn du diese Instanz verknüpfen darfst.

**Speichern und meine Logs öffnen** speichert deine Auswahl. Braucht sie einen Neustart, startet Dozzle einmal neu, wartet, bis es wieder da ist, und meldet dich mit dem gerade angelegten Konto an. Ist nichts ausgewählt, schließt es nur den Assistenten. Wenn du den Assistenten schließt, wird nichts gespeichert, und er öffnet sich nicht noch einmal von selbst.

Ist eine Einstellung bereits über ein Flag oder eine Umgebungsvariable festgelegt, ist sie schreibgeschützt und weist darauf hin.

Kann sich Dozzle nicht selbst neu starten (zum Beispiel, wenn es seinen eigenen Container nicht findet), zeigt der Assistent stattdessen die Umgebungsvariablen, die du in deine Compose-Datei eintragen kannst. Die Einstellungen zeigen dasselbe auf jeder Seite, solange Änderungen warten: ein Hinweis, der sie zählt, mit **Dozzle neu starten** oder diesen Zeilen.

### `/data` auf einem Volume behalten

Einstellungen und Benutzer werden in `/data` gespeichert, und ohne Volume wären sie beim nächsten Neuerstellen des Containers weg. Solange `/data` nicht auf einem Volume liegt, ist der Assistent schreibgeschützt und zeigt, wie du es einbindest.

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

### Alles Weitere

Das findest du in den Einstellungen:

- **Einstellungen → Sicherheit** enthält den [Shell-Zugriff](/de/guide/shell) und die Login-Optionen für einen Proxy und OpenID Connect.
- **Einstellungen → Hosts** fügt weitere Rechner über [Agents](/de/guide/agent) hinzu.
- **Einstellungen → Aktualisierungen** hält Dozzle und deine Container [nach Zeitplan aktuell](/de/guide/updates#auto-updating-containers).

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

- **Der Login wird zuerst gespeichert und mit demselben Neustart aktiv.** Lässt sich eine andere Auswahl nicht speichern, bleibt der Login trotzdem gespeichert.
- **Nur ein angemeldeter Benutzer kann Aktionen, Shell und automatische Updates ändern, Hosts hinzufügen oder entfernen oder Dozzle neu starten.** Der Benutzer braucht alle Rollen. Die Einstellungen folgen denselben Regeln und sagen, warum ein Wert schreibgeschützt ist.
- **Ohne Login bekommt nur eine neue Installation ein Zeitfenster von 15 Minuten.** Ist `authProvider` auf `none` gesetzt, lassen sich diese Einstellungen nur innerhalb von 15 Minuten nach dem ersten Start einer neuen Installation ändern, also einer, deren `/data` leer war. Eine Installation, die schon Daten aus früheren Starts hat, bekommt das Zeitfenster nie, ein Neustart des Hosts oder ein Image-Update kann es also nicht öffnen. Außerhalb des Zeitfensters nutzt du Umgebungsvariablen oder schaltest den Login ein.
- **Routen werden weiterhin beim Start festgelegt.** Der Assistent schreibt nur in `dozzle.yml`. Die Endpunkte für Aktionen und Shell werden beim Start von Dozzle registriert, genau wie bei Umgebungsvariablen, also wird nichts aktiviert, bevor Dozzle neu startet.
