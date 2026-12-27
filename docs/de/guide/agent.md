---
title: Agent-Modus
description: Betreibe Dozzle im Agent-Modus, um Logs entfernter Docker-Hosts über TLS anzuzeigen, Hosts in Gruppen zu ordnen und Agents mit einem eigenen Zertifikat abzusichern.
sourceHash: d29a734c15b5
---

# Agent-Modus

<Badge type="warning" text="Nur Docker" />

Dozzle kann im Agent-Modus laufen und damit Docker-Hosts für andere Dozzle-Instanzen zugänglich machen. Die gesamte Kommunikation läuft über eine mit TLS gesicherte Verbindung. Du kannst Dozzle also auf einem entfernten Host betreiben und dich von deinem lokalen Rechner aus damit verbinden.

> [!WARNING] Ein Agent ist nur so privat wie das Netzwerk, in dem er lauscht
> Das Zertifikat, das Dozzle mitbringt, ist in jeder Kopie des Images dasselbe. Es verschlüsselt die Verbindung, belegt aber nicht, wer am anderen Ende sitzt. Wer Port `7007` erreichen kann, verbindet sein eigenes Dozzle mit deinem Agent, liest jedes Log auf diesem Host und führt Befehle in dessen Containern aus. Aktionen oder Shell auf deinem eigenen Hub auszuschalten hindert sie nicht daran, Befehle oder Aktionen auszuführen. Das tut nur `DOZZLE_ENABLE_ACTIONS` oder `DOZZLE_ENABLE_SHELL` auf `false` am Agent selbst, und die Logs bleiben in jedem Fall lesbar, siehe [Aktionen und Shell deaktivieren](#disabling-actions-and-shell).
>
> Halte Port `7007` in einem privaten Netzwerk, und wenn der Agent von außerhalb erreichbar ist, [erzeuge dein eigenes Zertifikat](#eigene-zertifikate), damit Agents nur deinen Hub akzeptieren.

> [!NOTE] Du nutzt Docker Swarm?
> Wenn Sie Docker Swarm verwenden, gibt es zwei Möglichkeiten: 1. Sie installieren auf jedem Node einen Agenten sowie einen Dozzle-Server, der die Agenten miteinander verbindet, oder 2. Sie installieren auf jedem Node eine Dozzle-Instanz im „Swarm-Modus“. Dozzle erkennt sich dabei automatisch selbst und erstellt mithilfe des Swarm-Modus einen Cluster. Weitere Informationen finden Sie unter [Swarm-Modus](/de/guide/swarm-mode).

## <Icon icon="mdi:plus-box-outline" inline /> Einen Agent erstellen

Um einen Dozzle-Agent zu erstellen, startest du Dozzle mit dem Unterbefehl `agent`. Hier ein Beispiel:

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -v dozzle_agent_data:/data -p 7007:7007 amir20/dozzle:latest agent
```

```yaml [docker-compose.yml]
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_agent_data:/data
    ports:
      - 7007:7007

volumes:
  dozzle_agent_data:
```

:::

Eine zusätzliche Sicherheitsebene lässt sich erreichen, indem ein Proxy – der steuert, welche Endpunkte zugänglich sind – zwischen den Docker-Socket und die Anwendungen geschaltet wird, die darauf zugreifen müssen. Da Dozzle Informationen über Docker über einen Docker-Socket (standardmäßig `/var/run/docker.sock`) bezieht – der als Volume vom Host eingebunden wird –, ist ein Proxy erforderlich. Dieser Proxy stellt einen neuen Socket bereit, der Anfragen an den eigentlichen `docker.sock` weiterleitet. Das hier vorgestellte Projekt ermöglicht die Erstellung eines solchen Sockets, auf den Dozzle zugreifen kann:
https://github.com/wollomatic/socket-proxy
> [!NOTE] Verwendung von über ein Netzwerk bereitgestellten Docker-Sockets
Ein Dozzle-Agent stellt über ein „Bind Volume“ vom Host aus eine Verbindung zu einem Socket her; er ist daher nicht das geeignete Werkzeug für einen Docker-Socket, der über ein Netzwerk mittels Proxy bereitgestellt wird. Tatsächlich fungiert ein Dozzle-Agent ähnlich wie ein Proxy, der den `docker.sock`-Socket ausliest und über das Netzwerk zugänglich macht. Weitere Informationen – auch dazu, wie man einen über das Netzwerk bereitgestellten Docker-Socket anstelle eines Dozzle-Agenten nutzt – finden Sie unter [Remote-Hosts](/de/guide/remote-hosts).

Der Agent startet und lauscht auf Port `7007`. Über die Dozzle-Oberfläche verbindest du dich mit ihm, indem du IP-Adresse und Port des Agents angibst. Der Agent zeigt nur die Container, die auf dem Host verfügbar sind, auf dem er läuft.

> [!TIP]
> Du musst Port 7007 nicht freigeben, wenn du ein Docker-Netzwerk nutzt. Der Agent ist für andere Container im selben Netzwerk erreichbar. Das ist die sicherste Art, einen Agent zu betreiben, denn von außerhalb dieses Netzwerks kommt niemand an ihn heran.

## <Icon icon="mdi:connection" inline /> Mit einem Agent verbinden

Um dich mit einem Agent zu verbinden, gibst du dessen IP-Adresse und Port an. Hier ein Beispiel:

::: code-group

```sh
docker run -p 8080:8080 amir20/dozzle:latest --remote-agent agent:7007
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_REMOTE_AGENT=agent:7007
    ports:
      - 8080:8080 # Port der Dozzle-Oberfläche
```

:::

Beachte, dass du den lokalen Docker-Socket nicht einhängen musst, wenn du dich mit Agents verbindest. In dem Fall zeigt die Oberfläche nur die Container, die auf den Agents verfügbar sind.

> [!TIP]
> Wenn du die Container des Hosts ebenfalls in der Oberfläche sehen willst, hänge den Socket `docker.sock` ein, wie im Beispiel unter [Erste Schritte](/de/guide/getting-started) gezeigt.

> [!TIP]
> Du kannst dich mit mehreren Agents verbinden, indem du mehrere `DOZZLE_REMOTE_AGENT`-Umgebungsvariablen angibst. Zum Beispiel `DOZZLE_REMOTE_AGENT=agent1:7007,agent2:7007`.

> [!TIP]
> Im Server-Modus kannst du einen Agent auch in der Oberfläche hinzufügen, über **Host hinzufügen** am Ende der Host-Liste, unter **Einstellungen → Hosts** oder im Schritt Hosts des [Einrichtungsassistenten](/de/guide/setup-wizard). Dozzle verbindet sich mit dem Agent, bevor es ihn speichert, und der Host erscheint ohne Neustart. So hinzugefügte Agents werden in `/data/dozzle.yml` gespeichert, deshalb muss `/data` auf einem Volume liegen. Agents aus `DOZZLE_REMOTE_AGENT` bleiben unverändert und lassen sich nicht in der Oberfläche entfernen.

## <Icon icon="mdi:group" inline /> Host-Gruppen

Wenn du viele Agents über verschiedene Umgebungen hinweg betreibst, kannst du jeden Agent einer benannten Gruppe zuordnen. Gruppen erscheinen als aufklappbare Abschnitte in der Seitenleiste, und jede Gruppe hat einen Button zum Zusammenführen, der die Logs aller Hosts der Gruppe gemeinsam anzeigt.

Das Format der Verbindungszeichenfolge ist `endpoint|name|group`, wobei alle drei Teile optional sind:

| Format                          | Ergebnis                        |
| ------------------------------- | ------------------------------- |
| `agent:7007`                    | Kein eigener Name, keine Gruppe |
| `agent:7007\|web-1`             | Eigener Name, keine Gruppe      |
| `agent:7007\|web-1\|Production` | Eigener Name + Gruppe           |
| `agent:7007\|\|Production`      | Standard-Hostname + Gruppe      |

::: code-group

```sh
docker run -p 8080:8080 amir20/dozzle:latest \
  --remote-agent "agent1:7007|web-1|Production" \
  --remote-agent "agent2:7007|web-2|Production" \
  --remote-agent "agent3:7007|dev-1|Development"
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_REMOTE_AGENT=agent1:7007|web-1|Production,agent2:7007|web-2|Production,agent3:7007|dev-1|Development
    ports:
      - 8080:8080
```

:::

Die Seitenleiste zeigt dann:

```
▾ Production
    web-1
    web-2
▾ Development
    dev-1
  ungrouped-host   ← agents without a group appear below
```

Ein Klick auf das Zusammenführen-Symbol neben einem Gruppennamen öffnet eine kombinierte Logansicht, die von allen Hosts dieser Gruppe streamt. Die zusammengeführte Ansicht ist auch direkt unter `/host-group/<group-name>` erreichbar.

Agents ohne Gruppe funktionieren weiterhin genau wie zuvor und erscheinen unterhalb der gruppierten Abschnitte.

> [!TIP]
> Alarme für die Container eines Agents prüft und versendet der Agent selbst. Dozzle schickt dem Agent seine Alarmregeln bei jeder Verbindung, und der Agent legt eine Kopie in `/data` ab. Lege `/data` auf ein Volume, wenn der Agent nach einem Neustart weiter alarmieren soll, während Dozzle selbst nicht läuft, zum Beispiel wenn beide gleichzeitig aktualisiert werden.

## <Icon icon="mdi:alert-circle-outline" inline /> Häufige Probleme

### Agent taucht nicht auf

Wenn du `An agent with an existing ID was found. Removing the duplicate host.` siehst, hast du zwei Hosts mit derselben Server-ID.

Dozzle nutzt die Docker-API, um Informationen über Hosts zu sammeln. Jeder Agent braucht eine eindeutige Host-ID, die über Neustarts hinweg gleich bleibt, damit er korrekt identifiziert wird. Derzeit identifizieren Agents den Host entweder über die System-ID oder die Node-ID von Docker.

In einer Swarm-Umgebung wird dafür die Node-ID verwendet. Wenn dir auffällt, dass nicht alle Hosts sichtbar sind, kann das an doppelten Hosts mit derselben Host-ID liegen.

Um das zu beheben, solltest du `/var/lib/docker/engine-id` von deinem System entfernen und neu starten. Damit verschwinden Konflikte durch doppelte Host-IDs. Weitere Informationen und Tipps zur Fehlersuche findest du in der [FAQ](/de/guide/faq#i-am-seeing-duplicate-hosts-error-in-the-logs-how-do-i-fix-it).

## <Icon icon="mdi:cog-outline" inline /> Erweiterte Optionen

### Healthcheck einrichten

Du kannst für den Agent einen Healthcheck einrichten, ähnlich wie für die Haupt-Dozzle-Instanz. Im Agent-Modus prüft der Healthcheck die Verbindung des Agents zu Docker. Ist Docker nicht erreichbar, gilt der Agent als ungesund und wird in der Oberfläche nicht angezeigt.

Für den Healthcheck nutzt du den Unterbefehl `healthcheck`. Hier ein Beispiel:

```yml
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    healthcheck:
      test: ["CMD", "/dozzle", "healthcheck"]
      interval: 5s
      retries: 5
      start_period: 5s
      start_interval: 5s
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 7007:7007
```

### Namen des Agents ändern

Wie bei einer Dozzle-Instanz kannst du den Namen des Agents über die Umgebungsvariable `DOZZLE_HOSTNAME` ändern. Hier ein Beispiel:

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -p 7007:7007 amir20/dozzle:latest agent --hostname my-special-name
```

```yaml [docker-compose.yml]
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_HOSTNAME=my-special-name
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 7007:7007
```

:::

Damit heißt der Agent `my-special-name`, und dieser Name erscheint in der Oberfläche, wenn du dich mit dem Agent verbindest.

### Filter einrichten

Du kannst für den Agent Filter einrichten, um die Container einzuschränken, auf die er zugreifen kann. Diese Filter werden direkt an Docker weitergegeben und begrenzen, was Dozzle sehen kann.

```yaml
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_FILTER=label=color
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
```

Damit zeigt der Agent nur Container mit dem Label `color`. Beachte, dass diese Filter mit den Filtern der Oberfläche kombiniert werden, um die Container weiter einzugrenzen. Mehr zu den verschiedenen Filtertypen steht in der [Dokumentation zu Filtern](/de/guide/filters#ui-agents-and-user-filters).

### Aktionen und Shell deaktivieren {#disabling-actions-and-shell}

Aktionen und Shell funktionieren auf einem Agent nur, wenn sowohl der Hub als auch der Agent sie erlauben. Der Hub schaltet sie mit `DOZZLE_ENABLE_ACTIONS` und `DOZZLE_ENABLE_SHELL` ein. Ein Agent liest dieselben zwei Variablen: Nicht gesetzt, tut er, was der Hub erlaubt, auf `false` gesetzt, verweigert er. Das ist nützlich, wenn der Hub Aktionen für die meisten Hosts erlaubt, ein Host aber nur lesbar bleiben soll.

Agents erlauben standardmäßig absichtlich alles. Benutzer, [Rollen](/de/guide/authentication/simple) und Filter liegen alle auf dem Hub, also entscheidet der Hub an einer Stelle, wer was darf, und ein Agent führt nur aus, was sein Hub verlangt. Diese Variablen auf einem Agent auf `false` zu setzen ist eine zusätzliche Grenze für einen Host, keine zweite Stelle zur Rechteverwaltung.

```yaml
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_ENABLE_ACTIONS=false
      - DOZZLE_ENABLE_SHELL=false
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
```

`DOZZLE_ENABLE_ACTIONS=false` verweigert Starten, Stoppen, Neustarten, Entfernen, Aktualisieren, Zurücksetzen und Aufräumen. `DOZZLE_ENABLE_SHELL=false` verweigert Attach und Shell. Der Agent prüft das selbst, ein Fehler auf dem Hub kommt also nicht daran vorbei. Auf `true` gesetzt bewirken sie auf einem Agent allein nichts, denn der Hub muss sie trotzdem einschalten.

Der Agent teilt dem Hub diese Einstellungen beim Verbinden mit, und der Hub blendet die Schaltflächen für diesen Host aus. Verfügbare Updates werden weiterhin angezeigt, lassen sich aber nicht anwenden, und geplante Updates und Aufräumläufe überspringen den Host.

### Eigene Zertifikate

Dozzle bringt ein selbstsigniertes Zertifikat mit, das beide Seiten einander vorzeigen, und jede Seite vertraut genau diesem einen Zertifikat und keinem anderen. Es ist in die Binary kompiliert, also in jeder Dozzle-Installation identisch, und jeder kann es aus dem öffentlichen Image auslesen.

Damit bekommst du Verschlüsselung, aber keine Authentifizierung. Ein Agent kann deinen Hub nicht von einem fremden unterscheiden. Das Einzige, was Fremde aus einem mit Standardwerten gestarteten Agent heraushält, ist, dass sie Port `7007` nicht erreichen.

> [!WARNING] Wann du ein eigenes Zertifikat brauchst
> Ist Port `7007` für irgendetwas erreichbar, das du nicht kontrollierst, etwa weil er auf einem Host mit öffentlicher IP veröffentlicht wird, erzeuge dein eigenes Paar. Jede Installation, die das tut, bekommt ein Geheimnis, das sonst niemand hat.

Mit `generate-certs` schreibst du ein eindeutiges Paar:

```sh
docker run --rm -v "$PWD":/out amir20/dozzle:latest generate-certs --cert-out /out/dozzle_cert.pem --key-out /out/dozzle_key.pem
```

Kopiere beide Dateien auf den Hub und auf jeden Agent. Dozzle sucht sie unter `/dozzle_cert.pem` und `/dozzle_key.pem`, es genügt also, sie dorthin zu mounten. Über die Flags `--cert` und `--key` oder die Umgebungsvariablen `DOZZLE_CERT` und `DOZZLE_KEY` kannst du sie auch anderswo ablegen.

Behandle den Schlüssel wie ein Passwort. Wer ihn hat, kann sich mit deinen Agents verbinden, und ein Agent weist jeden Hub ab, der etwas anderes vorzeigt. Hub und Agents müssen deshalb dasselbe Paar bekommen und zusammen neu gestartet werden.

Hier ein Beispiel mit den Standardpfaden:

```yml
services:
  agent:
    image: amir20/dozzle:latest
    command: agent
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    secrets:
      - source: cert
        target: /dozzle_cert.pem
      - source: key
        target: /dozzle_key.pem
    ports:
      - 7007:7007
secrets:
  cert:
    file: ./cert.pem
  key:
    file: ./key.pem
```

Oder mit eigenen Pfaden über Umgebungsvariablen:

```yml
services:
  agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_CERT=/certs/my-cert.pem
      - DOZZLE_KEY=/certs/my-key.pem
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./certs:/certs
    ports:
      - 7007:7007
```

Oder über Kommandozeilen-Flags:

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -v ./certs:/certs -p 7007:7007 amir20/dozzle:latest agent --cert /certs/my-cert.pem --key /certs/my-key.pem
```

```yaml [docker-compose.yml]
services:
  agent:
    image: amir20/dozzle:latest
    command: agent --cert /certs/my-cert.pem --key /certs/my-key.pem
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./certs:/certs
    ports:
      - 7007:7007
```

:::

> [!TIP]
> Für Zertifikate sind Docker Secrets die bessere Wahl. Du kannst sie mit dem Befehl `docker secret create` anlegen oder wie im Beispiel oben über `docker-compose.yml`. Dieselben Zertifikate müssen auch der Dozzle-Instanz bereitgestellt werden, die sich mit dem Agent verbindet.

Damit werden Zertifikat und Schlüsseldatei in den Agent eingehängt. Der Agent nutzt diese Zertifikate für die Kommunikation. Dieselben Zertifikate müssen auch der Dozzle-Instanz bereitgestellt werden, die sich mit dem Agent verbindet.

Wenn du sie lieber mit openssl erzeugst als mit `generate-certs`:

```sh
$ openssl genpkey -algorithm Ed25519 -out key.pem
$ openssl req -new -key key.pem -out request.csr -subj "/C=US/ST=California/L=San Francisco/O=My Company"
$ openssl x509 -req -in request.csr -signkey key.pem -out cert.pem -days 365
```

### Privates Zertifikat für in der Oberfläche hinzugefügte Agents {#private-certificate}

Wenn du einen Agent über **Host hinzufügen** anlegst, hat der Dialog einen Schalter **Privates Zertifikat**. Für neue Hosts ist er standardmäßig an. Ist er an, kann sich nur dieses Dozzle mit dem Agent verbinden, auch wenn Port `7007` für andere erreichbar ist.

Beim ersten Mal erzeugt Dozzle ein eigenes Paar in `/data/agent_cert.pem` und `/data/agent_key.pem`. Das Paar wird nie ersetzt, private Agents funktionieren also über Neustarts und Updates hinweg weiter. Der Compose-Ausschnitt im Dialog übergibt das Paar über `DOZZLE_CERT_PEM` und `DOZZLE_KEY_PEM` an den Agent:

```yaml [docker-compose.yml]
services:
  dozzle-agent:
    image: amir20/dozzle:vX.Y.Z # same tag as your Dozzle
    command: agent
    environment:
      DOZZLE_CERT_PEM: |
        -----BEGIN CERTIFICATE-----
        ...
        -----END CERTIFICATE-----
      DOZZLE_KEY_PEM: |
        -----BEGIN PRIVATE KEY-----
        ...
        -----END PRIVATE KEY-----
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 7007:7007
```

Der Ausschnitt enthält den privaten Schlüssel, behandle ihn also wie ein Passwort. Der Schalter gilt pro Host: bestehende Agents und Agents, die mit ausgeschaltetem Schalter hinzugefügt wurden, behalten ihr Zertifikat. Dozzle merkt sich die privaten Agents unter `privateAgents` in `/data/dozzle.yml`. Läuft Dozzle bereits mit einem [eigenen Zertifikat](#eigene-zertifikate), gibt es den Schalter nicht, weil dann jeder Agent ohnehin dieses Paar braucht. Das Snippet verwendet dasselbe Image wie dein Dozzle. Ein älterer Agent ignoriert `DOZZLE_CERT_PEM` und `DOZZLE_KEY_PEM`, zeigt das eingebaute Zertifikat vor und wird abgewiesen.

## <Icon icon="mdi:compare-horizontal" inline /> Agents im Vergleich zu entfernten Verbindungen

Agents ähneln entfernten Verbindungen, haben aber einige Vorteile. Aus Gründen der Performance und Sicherheit sind Agents in der Regel die bessere Wahl. Hier ein Vergleich:

| Merkmal        | Agent                                     | Entfernte Verbindung                  |
| -------------- | ----------------------------------------- | ------------------------------------- |
| Performance    | Besser durch verteilte Last               | Schlechter in der Oberfläche          |
| Sicherheit     | Verschlüsselt, eigenes Zertifikat möglich | Unsicher oder Docker TLS              |
| Bedienung      | Ohne Aufwand einsatzbereit                | Erfordert Freigabe des Docker-Sockets |
| Berechtigungen | Voller Zugriff auf Docker                 | Über einen Proxy steuerbar            |
| Healthcheck    | Eingebauter Healthcheck                   | Kein Healthcheck                      |
| Filter         | Unterstützt Filter                        | Keine Unterstützung für Filter        |

Wenn du entfernte Verbindungen nutzen willst, sichere die Verbindung unbedingt mit Docker TLS oder einem Reverse Proxy ab.
