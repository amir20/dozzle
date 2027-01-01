---
title: Container-Updates
description: Wie Dozzle Docker-Container auf neuere Images prüft und sie von Hand oder nach Zeitplan aktualisiert, mit automatischem Zurückrollen und Aufräumen alter Images.
sourceHash: ab12e5c1e7cc
---

# Container-Updates

Dozzle prüft deine Container auf neuere Images und aktualisiert sie: einzeln auf der Seite der App, mehrere auf einmal über die Startseite oder nach Zeitplan. Die Prüfung funktioniert ohne weitere Einrichtung. Für Updates müssen [Aktionen](/de/guide/actions) eingeschaltet sein.

Jedes Update wird überwacht, und der alte Container kommt zurück, wenn der neue nicht stabil läuft. Du kommst von Watchtower? Siehe [Umstieg von Watchtower](/de/guide/moving-from-watchtower).

## So läuft ein Update ab {#how-an-update-works}

Der alte Container bleibt umbenannt erhalten, bis der neue 10 Sekunden lang ohne Neustart gelaufen ist und, falls sein Image einen Healthcheck hat, als gesund gemeldet wurde. Startet der neue Container nicht, beendet er sich, startet er neu oder wird er ungesund, entfernt Dozzle ihn und stellt den alten wieder her. Das Update meldet dann **zurückgerollt** mit dem Grund. Der neue Container bekommt das Label `dev.dozzle.previous-image` mit der Image-ID, die er ersetzt hat, und `dev.dozzle.previous-ref` mit dem Digest `repo@sha256:…` dieses Images (fehlt bei lokal gebauten Images). Ein gestoppter Container wird nie aktualisiert, denn er kann absichtlich gestoppt sein. Ein neueres Image wird für ihn weiterhin angezeigt, aber **Aktualisieren** wird nicht angeboten, der Zeitplan überspringt ihn, und ein Update, das trotzdem angefordert wird, etwa aus Dozzle Cloud, wird mit „Starten Sie zuerst den Container“ abgelehnt. Sobald er läuft, lässt er sich aktualisieren.

### Langsam startende Container {#slow-starting-containers}

Dozzle wartet auf einen Healthcheck so lange, wie der Healthcheck selbst für eine Entscheidung braucht: seine `start_period`, dann `retries + 1` Prüfungen von je `interval` plus `timeout`, nie weniger als 3 und nie mehr als 10 Minuten. Mit Dockers Standardwerten sind das 4 Minuten. Ein Container, der eine Weile zum Starten braucht, sollte `start_period` setzen. Dann meldet Docker ihn nicht als unhealthy, solange er noch lädt, und Dozzle wartet ebenso lange.

Um die Wartezeit selbst festzulegen oder länger als 10 Minuten zu warten, versieh den Container mit dem Label `dev.dozzle.update.health-timeout` und einer Dauer wie `15m`. Das Label zählt nur, wenn es am Container gesetzt ist. Eines, das aus dem Image stammt, wird ignoriert. Rollbacks warten genauso, ebenso [Remote-Agents](/de/guide/agent) ab dieser Version.

```yaml
services:
  ollama:
    image: ollama/ollama
    healthcheck:
      test: ["CMD", "ollama", "list"]
      start_period: 10m
    labels:
      dev.dozzle.update.health-timeout: 15m
```

## Update-Prüfung {#update-checking}

Dozzle prüft, ob das Image, das ein Container ausführt, noch dasselbe ist, das seine Registry ausliefert. Weichen sie voneinander ab, zeigt die Seite der App das neben der Version an, und die Startseite listet die App unter **Ausstehende Updates**.

Die Prüfung fragt bei der Registry den Digest des Tags ab, aus dem der Container erstellt wurde, und vergleicht ihn mit dem Digest, den der Container tatsächlich ausführt. Das passiert über eine `HEAD`-Anfrage auf das Image-Manifest, es werden also keine Layer heruntergeladen und es zählt nicht gegen die Pull-Limits von Docker Hub. Antworten werden sechs Stunden zwischengespeichert, und dasselbe Image wird immer nur einmal abgefragt, egal wie viele Container oder Hosts es ausführen.

Da gegen das verglichen wird, was der Container _ausführt_, gilt ein Container so lange als veraltet, bis er neu erstellt wird, selbst wenn ein neueres Image bereits auf den Host geladen wurde.

### Welchem Tag gefolgt wird {#which-tag-is-followed}

Dozzle folgt immer nur genau dem Tag in der Image-Referenz des Containers, so wie Watchtower auch. Andere Tags schaut es sich nie an, und Versionsnummern vergleicht es nicht. Ein Update heißt also immer „dieses Tag zeigt jetzt auf ein anderes Image“, und beim Aktualisieren wird dasselbe Tag erneut gezogen. Wie weit ein Container springen kann, entscheidet das Tag, das du wählst:

| Image-Referenz                               | Was ein Update bringt                                                                      |
| -------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `nginx:latest`                               | Was der Herausgeber als latest bezeichnet, auch eine neue Hauptversion                     |
| `postgres:18`                                | Neue 18.x-Releases, sofern der Herausgeber das Tag `18` mitwandern lässt                   |
| `postgres:18.1`                              | Patch-Releases und Neu-Builds von 18.1, sofern der Herausgeber dieses Tag verschiebt       |
| `linuxserver/speedtest-tracker:1.15.0`       | Nur Neu-Builds von 1.15.0 (zum Beispiel `1.15.0-ls175` auf `1.15.0-ls176`)                 |
| `linuxserver/speedtest-tracker:1.15.0-ls176` | Nichts, außer der Herausgeber pusht genau dieses Tag erneut                                |
| `postgres:18@sha256:…`                       | Nichts. Ein auf einen Digest gepinntes Image wird [nicht geprüft](#what-cannot-be-checked) |

Um auf einer Minor-Version zu bleiben, muss der Herausgeber dafür ein Tag veröffentlichen. Veröffentlicht er nur vollständige Versionen, pinne eine davon und ändere sie selbst, wenn du weiterziehen willst. Ein Tag kann außerdem an Ort und Stelle neu gebaut werden, oft wegen eines gepatchten Basis-Images. Ein Update kann also dieselbe Versionsnummer tragen, die der Container schon hatte.

Die Prüfung ist unabhängig von den Aktionen. Zu wissen, dass ein Container veraltet ist, ist nützlich, egal ob Dozzle etwas dagegen unternehmen darf oder nicht, der Hinweis erscheint also auch, wenn `DOZZLE_ENABLE_ACTIONS` aus ist. Nur die Schaltfläche `Update` setzt Aktionen voraus.

### Auf eine Version aktualisieren {#updating-to-a-version}

**Auf Version aktualisieren** im Menü eines Containers wechselt ihn auf ein anderes Tag desselben Images, neuer oder älter. Im Dialog steht zunächst das aktuelle Tag, darunter die Tags aus der Registry, die sich beim Tippen filtern. Nach der Änderung lädt Dozzle dieses Tag und tauscht den Container [wie bei jedem Update](#how-an-update-works) aus. Bleibt der neue nicht am Laufen, kommt der alte zurück. Ab dann folgt der Container dem neuen Tag. Ist Dozzle Cloud verknüpft, kannst du dasselbe auch dort im Chat anfragen.

Dozzle ändert die Datei nicht, aus der der Container erstellt wurde. Ändere das Tag auch dort, sonst kehrt das nächste `docker compose up` zum alten zurück. Bei Swarm wechselt der ganze Service mit allen Replikas, und Swarm rollt ihn nach den Update-Einstellungen des Services aus; ein späteres `docker stack deploy` kehrt zum Tag in der Stack-Datei zurück. Auch Dozzle selbst und seine Agents lassen sich so umstellen, aber eine ältere Version lässt sich eventuell nicht mehr aus Dozzle zurückändern, nur auf dem Server. Kubernetes unterstützt das nicht, ein Dozzle in Podman für seinen eigenen Container ebenso wenig, und ein [entfernter Agent](/de/guide/agent) braucht eine Version, die es unterstützt.

### Release Notes {#release-notes}

Ist ein Update verfügbar, verlinkt Dozzle auf die Release Notes des Images, damit du vorher nach Breaking Changes schauen kannst. Der Link stammt aus den Labels, die das Image ohnehin mitbringt: Ein GitHub-Repository in `org.opencontainers.image.source` (oder im älteren `org.label-schema.vcs-url`) führt zur Releases-Seite dieses Repositorys. Viele veröffentlichte Images setzen das Label, die meisten offiziellen Docker-Hub-Images wie `nginx` und `postgres` aber nicht, und manche verweisen auf ein Packaging-Repository statt auf die Anwendung selbst.

Um den Link zu setzen oder zu korrigieren, versieh den Container mit einer beliebigen `http`- oder `https`-URL:

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18
    labels:
      dev.dozzle.releases: https://www.postgresql.org/docs/release/
```

### Abschalten

`DOZZLE_IMAGE_CHECK_MODE` steuert, ob Dozzle überhaupt Registries kontaktiert.

| Wert        | Verhalten                                                                                      |
| ----------- | ---------------------------------------------------------------------------------------------- |
| `automatic` | Prüft im Hintergrund, sobald ein Container angesehen wird.                                     |
| `manual`    | Prüft nie von selbst. Das Menü bietet die Aktion "Nach Updates suchen" an.                     |
| `off`       | Die Funktion ist weg. Es wird kein Endpunkt registriert und es werden keine Anfragen gestellt. |

Standardmäßig übernimmt sie den Wert von `DOZZLE_RELEASE_CHECK_MODE`. Wenn du Dozzle also schon gesagt hast, dass es Releases nicht automatisch abrufen soll, prüft es auch Images nicht automatisch.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOZZLE_IMAGE_CHECK_MODE: off
```

Um einen einzelnen Container nicht mehr zu prüfen, etwa einen bewusst auf eine Version gepinnten, versiehst du ihn mit einem Label. Damit bleibt er auch aus dem [Zeitplan für automatische Updates](#auto-updating-containers) heraus.

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18-alpine
    labels:
      dev.dozzle.update: off
```

Bei einem gefundenen Update kann auch eine Benachrichtigung erscheinen. Sie ist standardmäßig aus und findet sich unter den Einstellungen.

### Was sich nicht prüfen lässt {#what-cannot-be-checked}

Bei manchen Containern gibt es nichts zu vergleichen, und Dozzle bleibt still statt zu raten:

- Lokal gebaute Images, die keinen Registry-Digest tragen
- Referenzen, die auf einen Digest gepinnt sind und sich daher nicht verändern können. Swarm hängt an jedes bereitgestellte Image einen Digest an, deshalb folgt ein als `nginx:latest` bereitgestellter Service weiterhin seinem Tag. Ein Digest in der Stack-Datei selbst gilt als gepinnt.
- Private Registries, für die Dozzle keine [Zugangsdaten](#private-registries) hat. In Kubernetes gilt das auch für Images, die über `imagePullSecrets` geladen werden, solange dasselbe Secret nicht gemountet ist.

### Kubernetes

Im Kubernetes-Modus vergleicht die Prüfung den Digest aus dem Pod-Status mit der Registry. Auf containerd-Clustern wie k3s, EKS und GKE funktioniert das ohne zusätzliche Berechtigungen. Der Hinweis dient nur zur Information und kommt nie mit einem `Update`-Button, weil das Image eines Pods zu seinem Workload gehört. Bei einem wandernden Tag wie `:latest` mit `imagePullPolicy: Always` holt ein [Rollout-Neustart](/de/guide/k8s#rollout-restart) das neue Image. Alles andere ist eine Änderung an der Spec des Workloads. **Ausstehende Updates** und die Update-Schublade werden im Kubernetes-Modus nicht angezeigt.

### Dozzle selbst aktualisieren

Die `Update`-Aktion am eigenen Container von Dozzle aktualisiert Dozzle an Ort und Stelle. Sie zieht das neue Image und übergibt den Austausch an einen kurzlebigen Hilfscontainer, Dozzle ist also ein paar Sekunden weg und kommt mit der neuen Version, derselben Konfiguration und denselben Volumes zurück. Das geht auch nach Zeitplan. Unter [So funktioniert das Selbst-Update](/de/guide/setup-wizard#self-update) steht, was erhalten bleibt und welche Setups nicht unterstützt werden. Läuft Dozzle als Swarm-Service, wird es über den Orchestrator aktualisiert. Dozzle-Agents auf anderen Hosts sind gewöhnliche Container und aktualisieren sich wie alles andere.

## Private Registries {#private-registries}

Dozzle prüft und aktualisiert Images aus privaten Registries mit den Zugangsdaten aus einer Docker-`config.json`, also der Datei, die `docker login` schreibt und Watchtower liest. Auf dem Host angemeldet zu sein genügt nicht. Dozzle läuft in einem Container, und der Docker-Daemon liest diese Datei nicht, also muss sie gemountet werden:

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOCKER_CONFIG: /docker
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ~/.docker:/docker:ro
```

`DOCKER_CONFIG` nennt das Verzeichnis mit der `config.json`. Ohne die Variable sucht Dozzle nach `/config.json`, ein Watchtower-Mount von `~/.docker/config.json:/config.json` funktioniert also auch. Besser ist das Verzeichnis: `docker login` ersetzt die Datei, und ein Mount einer einzelnen Datei zeigt weiter die alte. Änderungen werden ohne Neustart übernommen.

Um diese Zugangsdaten von deinen eigenen zu trennen, schreib eine eigene Datei für Dozzle, am besten mit einem Access-Token, das nur lesen darf. Für Docker Hub lautet der Schlüssel `https://index.docker.io/v1/`. Den `auth`-Wert erzeugst du so:

```json [config.json]
{
  "auths": {
    "registry.example.com": { "auth": "dXNlcm5hbWU6cGFzc3dvcmQ=" }
  }
}
```

```sh
printf '%s' 'username:password' | base64 | tr -d '\n'
```

Zugangsdaten gehen immer nur an die Registry, unter der sie eingetragen sind. Lehnt die Registry sie ab, versucht Dozzle es ohne sie, sodass abgelaufene Zugangsdaten öffentliche Images nicht stören. Swarm-Services sind die Ausnahme, siehe unten.

### Wo die Datei hingehört

Die Datei wird dort gelesen, wo Prüfung und Pull stattfinden. Mit [Agents](/de/guide/agent) braucht also jeder Agent eine eigene Kopie, auf dieselbe Weise gemountet. Bei [Remote-Hosts](/de/guide/remote-hosts) liest Dozzle seine eigene Kopie und schickt die Zugangsdaten beim Pull an den entfernten Daemon.

Im [Swarm-Modus](/de/guide/swarm-mode) erreicht ein Secret jeden Node. Erstelle es mit `docker secret create registry_login ~/.docker/config.json`. Service-Updates geben die Zugangsdaten an den Manager weiter, wie `docker service update --with-registry-auth`. Die Nodes pullen dann damit und versuchen es nicht ohne sie, sodass abgelehnte Zugangsdaten das Update auch bei einem öffentlichen Image scheitern lassen: Entferne einen abgelaufenen Eintrag, statt ihn stehen zu lassen. Ein Secret lässt sich nicht ändern, neue Zugangsdaten brauchen also ein neues Secret und ein erneutes Deployment.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    secrets:
      - source: registry_login
        target: /config.json

secrets:
  registry_login:
    external: true
```

In [Kubernetes](/de/guide/k8s) mountest du das Secret, das deine `imagePullSecrets` bereits verwenden. Es muss im Namespace von Dozzle liegen, kopiere es also dorthin, wenn deine Apps in einem anderen laufen. Dozzle liest es nur für die Prüfung und braucht keine zusätzlichen Berechtigungen:

```yaml
env:
  - name: DOCKER_CONFIG
    value: /docker
volumeMounts:
  - name: registry-login
    mountPath: /docker
    readOnly: true
volumes:
  - name: registry-login
    secret:
      secretName: regcred
      items:
        - key: .dockerconfigjson
          path: config.json
```

### Was nicht unterstützt wird

- Credential Helper (`credsStore` und `credHelpers`), dazu gehört auch der Schlüsselbund von Docker Desktop. Das Dozzle-Image enthält keine Helper und schreibt eine Warnung ins Log, wenn eine Konfiguration einen voraussetzt. Schreib stattdessen eine Datei mit einem `auth`-Eintrag.
- Zugangsdaten, die von selbst ablaufen, etwa Amazon-ECR-Tokens, da sie niemand erneuert.
- Identity Tokens (`identitytoken` in der `config.json`).
- Watchtowers `REPO_USER` und `REPO_PASS`, die dieselben Zugangsdaten an jede Registry schicken würden.

## Mehrere Container auf einmal aktualisieren

Die Startseite prüft alle Container in einem Durchgang. Apps mit einem neueren Image stehen unter **Ausstehende Updates**, mit der laufenden und der neuen Version. In der App-Liste bekommen sie außerdem einen kleinen Ring neben ihrem Namen. Mit eingeschalteten Aktionen aktualisiert **Aktualisieren** neben einer App alle ihre Kopien. **Alle aktualisieren** und der Ring öffnen die Update-Schublade, die jeden Container mit einem neueren Image auflistet, alle bereits ausgewählt. Entferne den Haken bei allem, was du in Ruhe lassen willst, und drücke dann **Aktualisieren**.

Hosts werden parallel aktualisiert, und jeder Host aktualisiert einen Container nach dem anderen, damit kein Daemon ein Dutzend Images gleichzeitig ziehen muss. Die Schublade zeigt, wie jeder Container die Phasen **Lädt**, **Neu erstellen** und **Aktualisiert** durchläuft, und ein Fehler bei einem Container hält die übrigen nicht auf. Das Update läuft auf dem Server, das Schließen des Tabs unterbricht es also nicht. Öffnest du die Schublade erneut, zeigt sie den aktuellen Stand.

Steht der eigene Container von Dozzle in der Liste, kommt er immer zuletzt dran, weil sein Update Dozzle neu startet.

Mit `DOZZLE_IMAGE_CHECK_MODE=manual` wird nichts aufgelistet, bis du über der App-Liste auf **Nach Updates suchen** drückst. Mit ausgeschalteten Aktionen listet die Startseite die Updates weiterhin auf, nur ohne die Buttons zum Installieren.

## Container automatisch aktualisieren {#auto-updating-containers}

Dozzle kann Container nach Zeitplan aktualisieren. Eingerichtet wird das unter **Einstellungen → Aktualisierungen**:

- **Wann:** aus, täglich oder wöchentlich am Sonntag, zu einer Uhrzeit. Entspricht `DOZZLE_AUTO_UPDATE` und `DOZZLE_AUTO_UPDATE_TIME`.
- **Welche Container:** **Nur Dozzle**, **Container mit Label** (Standard) oder **Alles**. Dozzle selbst folgt dem Zeitplan in allen drei Fällen. Entspricht `DOZZLE_UPDATE_CONTAINERS` (`off`, `labelled` oder `all`).
- **Vor dem Aktualisieren warten:** aus (Standard), 3 Tage oder 7 Tage. Siehe [Vor dem Aktualisieren warten](#waiting-before-updating). Entspricht `DOZZLE_AUTO_UPDATE_DELAY`, in Tagen.

Ein Label am Container entscheidet den Rest:

| `dev.dozzle.update` | Was passiert                                                                                                                |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `auto`              | Wird nach Zeitplan aktualisiert, außer **Welche Container** steht auf **Nur Dozzle**                                        |
| _(kein Label)_      | Wird bei **Alles** nach Zeitplan aktualisiert. Sonst geprüft und als Update angezeigt, das du selbst einspielst             |
| `check`             | Wird geprüft und als Update angezeigt, aber nie von Dozzle aktualisiert. Aktualisiere ihn selbst, etwa mit `docker compose` |
| `off`               | Wird nie geprüft und nie aktualisiert                                                                                       |

```yaml
services:
  app:
    image: ghcr.io/example/app:latest
    labels:
      dev.dozzle.update: auto
```

Ältere Labels funktionieren weiter: `dev.dozzle.auto-update=true` gilt als `auto` und `dev.dozzle.update-check=false` als `off`.

Zur geplanten Zeit prüft Dozzle jeden Container im Zeitplan gegen seine Registry und aktualisiert nur die, für die es ein neueres Image gibt, Dozzle selbst zuletzt. Jedes Update ist der oben beschriebene sichere Austausch: Bleibt ein neuer Container nicht stabil, kommt der alte zurück. Übersprungen werden Container, die gestoppt oder ungesund sind, die Dozzle [nicht prüfen kann](#was-sich-nicht-prufen-lasst) oder die vom angebotenen Image [zurückgerollt](#rolling-back) wurden. **Einstellungen → Aktualisierungen** listet die Container, die der nächste Lauf aktualisiert.

Bei **Alles** kann eine Datenbank auf einem beweglichen Tag wie `postgres:latest` auf eine Hauptversion springen, deren Datendateien sie nicht lesen kann. Wählst du **Alles**, werden die Container aufgelistet, die Daten in benannten Volumes halten. Gib ihnen das Label `dev.dozzle.update: off`, um sie herauszunehmen.

**Welche Container** wird als `updateContainers` in der [`dozzle.yml`](/de/guide/setup-wizard#dozzle-yml) gespeichert. Eine Änderung in der Oberfläche braucht deshalb `/data` auf einem Volume. Automatische Updates laufen im Servermodus, auch für Container auf [Remote-Agents](/de/guide/agent), und setzen eingeschaltete Aktionen voraus. Du kommst von Watchtower? Siehe [Umstieg von Watchtower](/de/guide/moving-from-watchtower).

### Vor dem Aktualisieren warten {#waiting-before-updating}

Eine fehlerhafte Version wird oft innerhalb weniger Tage bemerkt und zurückgezogen. Ist **Vor dem Aktualisieren warten** eingestellt, rührt der Zeitplan ein neueres Image erst an, wenn Dozzle es seit so vielen Tagen kennt. **Einstellungen → Aktualisierungen** zeigt, wie lange jeder Container noch wartet. Auch das Update von Dozzle selbst wartet.

- Die Wartezeit beginnt, wenn ein geplanter Lauf, das Dashboard oder **Einstellungen → Aktualisierungen** das Image zum ersten Mal findet. Das Build-Datum im Image zählt nicht, denn das setzt, wer das Image gebaut hat. Solange das Warten ausgeschaltet ist, wird nichts gezählt.
- Für jedes neuere Image beginnt eine eigene Wartezeit. Ein Image-Tag, der täglich neu gebaut wird, übersteht eine Wartezeit von 3 Tagen nie. Lass das Warten dann aus oder aktualisiere einen solchen Container selbst.
- Bei einem wöchentlichen Zeitplan wird ein Update am ersten Sonntag nach Ablauf der Wartezeit eingespielt.
- Aktualisierst du von Hand, wird nie gewartet. Ein Sicherheitsfix lässt sich also sofort einspielen.

Dozzle merkt sich das in `auto-update-seen.json` in `/data`. Ohne Volume dort beginnt jede Wartezeit von vorn, wenn Dozzle neu erstellt wird.

## Alte Images aufräumen {#cleaning-up-old-images}

Jedes Update lässt das ersetzte Image auf dem Host zurück, deshalb entfernt Dozzle nach einem Update alte Images, ähnlich wie Watchtowers `--cleanup`. Das passiert immer, bei jedem Update: geplant, über die Aktion `Update` eines Containers oder über die Update-Leiste. Es muss nichts eingeschaltet werden.

Dozzle behält das Image, mit dem der Container bisher lief, damit er noch dorthin zurück kann, und entfernt das davor. Ein Update von 1.4.1 auf 1.4.2 entfernt 1.4.0 und behält 1.4.1, sodass jeder Container höchstens ein Ersatz-Image behält. Ein Image mit eigenem Tag wird nie entfernt, daher bleiben beim [Wechsel zwischen Versionen](#updating-to-a-version) die früheren auf der Festplatte. Welches Image entfernt wird, liest Dozzle aus dem Label `dev.dozzle.previous-image` des alten Containers. Das erste Update eines Containers entfernt deshalb nichts.

Aufgeräumt wird erst, wenn das Update durch ist und der alte Container entfernt ist. Ein zurückgerolltes Update entfernt nichts. Dozzle entfernt nur ein Image ohne Tag, das kein Container nutzt: Ein Image, das noch ein Tag hat, etwa eines, das du selbst gepullt oder gebaut hast, bleibt erhalten, und das Entfernen geschieht ohne Zwang, also verweigert Docker es, solange ein anderer Container es noch nutzt, ob laufend oder gestoppt. Eine Weigerung lässt das Update nie fehlschlagen.

Container auf [Remote-Agents](/de/guide/agent) werden genauso aufgeräumt, ebenso der eigene Container von Dozzle: Der Hilfscontainer des [Selbst-Updates](/de/guide/setup-wizard#self-update) entfernt das Image vor dem vorherigen, sobald das neue Dozzle stabil läuft. Swarm-Services, auch ein als Swarm-Service laufendes Dozzle, werden nicht aufgeräumt, da jeder Node seine eigenen Images hat und Swarm seinen Task-Verlauf selbst bereinigt.

## Zurückrollen <CloudBadge /> {#rolling-back}

Ein Update zurückzurollen ist eine Funktion von [Dozzle Cloud](/de/guide/dozzle-cloud). Dozzle Cloud beobachtet jedes Update aus dem Zeitplan und bietet an, es zurückzurollen, wenn die neue Version Fehler zeigt. Dozzle tauscht den Container dann zurück auf das Image, das er vorher lief und das sein Label `dev.dozzle.previous-image` nennt, genauso wie bei einem Update: Der aktuelle Container bleibt erhalten, bis das vorherige Image stabil läuft, und kommt zurück, wenn nicht. Einstellungen und Volumes bleiben, wie sie sind. Es wird nichts heruntergeladen: Liegt das vorherige Image nicht mehr auf dem Host, schlägt das Zurückrollen fehl und der Container bleibt unverändert.

Der zurückgerollte Container bekommt das Label `dev.dozzle.rolled-back-from` mit dem Image, das er verlassen hat, und der Zeitplan für automatische Updates lässt ihn in Ruhe, bis sein Tag auf ein neueres Image zeigt. Sobald das Zurückrollen stabil läuft, wird das verlassene Image wie jedes alte Image [aufgeräumt](#cleaning-up-old-images), also nur entfernt, wenn kein Tag mehr darauf zeigt.

Zurückrollen funktioniert für eigenständige Container, auch auf [Remote-Agents](/de/guide/agent). Für Swarm-Services, Kubernetes und den eigenen Container von Dozzle ist es nicht verfügbar.

## Updates in der Log-Ansicht

Das Log einer App läuft weiter, wenn ihr Container ersetzt wird, und eine Markierung zeigt, wo der neue Container beginnt. Hat Dozzle das Update gemacht, nach Zeitplan, aus der Dozzle-Oberfläche oder aus Dozzle Cloud, nennt die Markierung das Image vorher und nachher und wer das Update gestartet hat. Der Streifen mit dem Log-Volumen über dem Log hat zur selben Zeit eine Markierung. Auch ein rückgängig gemachtes Update wird markiert. Dozzle hält seine letzten Updates im Speicher, nach einem Neustart von Dozzle ist die Markierung also weg. Wird ein Container auf anderem Weg ersetzt, etwa mit `docker compose up`, steht dort stattdessen **Container ersetzt**.

<CloudBadge /> Ist Dozzle Cloud verbunden, zeigt die Markierung außerdem, wie Dozzle Cloud das Update einschätzt, mit einem Link dorthin. Auch ein Zurückrollen wird markiert, und die Markierungen von Updates aus dem Zeitplan und von Zurückrollungen kommen nach einem Neustart wieder.
