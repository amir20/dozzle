---
title: Speicherbelegung der Container
description: Wie Dozzle den Speicherplatz jedes Docker-Containers und seiner Volumes misst, was nicht mitgezählt wird, und wie du ungenutzte Images, Volumes und Build-Cache aufräumst.
sourceHash: 108315543cae
---

# Speicherbelegung der Container

Die Spalte **Datenträger** in der App-Liste auf der Startseite zeigt, wie viel Speicherplatz jede App belegt, für laufende und gestoppte Apps gleichermaßen. Sie addiert zwei Dinge, die Docker messen kann: was die Container der App in ihr eigenes Dateisystem geschrieben haben, und die Docker-Volumes, die sie einbinden. Kopien einer App werden zusammengezählt. Fahre mit der Maus über den Wert, um jeden Teil zu sehen.

Die Größen sind in binären Einheiten, sodass Dockers `20.5kB` hier als `20 KB` erscheint.

## Was gezählt wird

- **Die beschreibbare Schicht**: jede Datei, die ein Container außerhalb seiner Mounts anlegt oder ändert, etwa temporäre Dateien, Caches oder Pakete, die nach dem Start installiert wurden. Das ist der erste Wert in der Spalte `SIZE` von `docker ps -s`.
- **Volumes**, benannte wie anonyme, die der Container einbindet. Das sind die Größen, die `docker system df -v` auflistet. Ein Volume, das sich Kopien derselben App teilen, zählt einmal. Eines, das sich verschiedene Apps teilen, zählt bei jeder von ihnen, und der Tooltip weist darauf hin, dass es geteilt ist.

Nicht gezählt werden:

- **Bind Mounts**, etwa `./data:/var/lib/postgresql/data`
- **Das Image**, auf dem der Container läuft und das sich alle Container dieses Images teilen
- **Dockers eigene Logdatei** für den Container
- **Volumes, die kein Container nutzt**, da es für sie keine Zeile gibt, in der sie erscheinen könnten. Sie zählen stattdessen zum [freigebbaren Speicher](#freigebbarer-speicher) des Hosts.

## Bind Mounts

Docker weiß nichts über den Inhalt eines Host-Ordners, den du per Bind Mount einbindest, und um einen zu messen, muss jede Datei darin durchlaufen werden, was Dozzle nicht macht. Eine Datenbank, die ihre Daten in einem Bind Mount ablegt, zeigt hier ein paar KB, auch wenn sie viele GB enthält. Um einen zu messen, führe auf dem Host Folgendes aus:

```sh
du -sh /data/postgres
```

Um den Datenträger im Blick zu behalten, auf dem diese Ordner liegen, binde ihn auf der Host-Karte ein, wie unter [Host-Metriken](/de/guide/host-metrics#weitere-laufwerke) beschrieben.

## Freigebbarer Speicher

Die Host-Karte zeigt **Freigebbar** neben ihrer Datenträger-Anzeige: Speicher, den Dinge belegen, die kein Container nutzt, dieselbe Summe wie in der Spalte `RECLAIMABLE` von `docker system df`. Fahre mit der Maus darüber, um zu sehen, wie viel davon auf ungenutzte Images, ungenutzte Volumes, gestoppte Container und den Build-Cache entfällt. Der Wert wird zusammen mit den Volumes aktualisiert, also höchstens alle 20 Minuten.

### Aufräumen

Sind [Aktionen](/de/guide/actions) aktiviert, kann dasselbe Popover löschen, was es auflistet. Haken Sie die Arten an, die weg sollen, und klicken Sie auf **Aufräumen**. Dozzle zeigt genau, was gelöscht wird, und fragt nach, bevor etwas verschwindet. Danach misst es den Host erneut, sodass die Zahlen sofort stimmen.

Jede Art führt den passenden Prune-Befehl aus:

- **Ungenutzte Images**: `docker image prune -a`. Ein gestoppter Stack lädt seine Images beim nächsten Start erneut herunter.
- **Ungenutzte Volumes**: `docker volume prune -a`, das auch benannte Volumes entfernt. Sie sind anfangs nicht angehakt und brauchen eine zweite Bestätigung, denn ein Volume, das gerade kein Container nutzt, kann trotzdem die Datenbank eines Containers enthalten, der nur für ein Redeploy entfernt wurde.
- **Gestoppte Container**: `docker container prune`, außer Containern mit dem Label `dev.dozzle.keep=true`
- **Build-Cache**: `docker builder prune -a`

Ein [Agent](/de/guide/agent), der älter ist als das Dozzle, an das er berichtet, kann nicht aufräumen, und das Popover sagt das auch.

### Nach Zeitplan

Unter **Automatisch aufräumen** unten im selben Popover wählst du täglich oder wöchentlich (Sonntag) und eine Uhrzeit in der Zeitzone des Servers. Standard ist aus. Aktiviere die Arten, die bei jedem verbundenen Host zum Zeitplan gelöscht werden: ungenutzte Images, gestoppte Container und Build-Cache. Ungenutzte Volumes sind nicht Teil des Zeitplans; entferne sie bei Bedarf im Popover „Freigebbar“ oben. Standard sind alle drei Arten an. Derselbe Zeitplan steht unter **Einstellungen → Updates**. Das Popover zeigt, wie viel der letzte Lauf freigegeben hat.

Ein Container, den du absichtlich gestoppt lässt, etwa einer, den du nur zu einer festen Uhrzeit startest, würde verschwinden, wenn gestoppte Container dabei sind. Gib ihm das Label `dev.dozzle.keep=true`, dann entfernt ihn kein Aufräumen, weder von Hand noch nach Zeitplan. Auch sein Image bleibt, da der Container es weiterhin nutzt, und keines von beiden zählt zum freigebbaren Speicher.

```yaml
services:
  backup:
    image: restic/restic
    labels:
      dev.dozzle.keep: "true"
```

Zeitplan und Arten werden in `dozzle.yml` neben den Einstellungen für [automatische Updates](/de/guide/updates#auto-updating-containers) gespeichert und gelten ohne Neustart:

```yaml
autoPrune: weekly
autoPruneTime: "04:00"
autoPruneKinds:
  images: true
  buildCache: true
  containers: true
```

Eine Art, die in `autoPruneKinds` fehlt, bleibt an. Setze sie auf `false`, um sie vom Aufräumen auszunehmen. Steht dort ein Name, den Dozzle nicht kennt, etwa `container`, löscht der Zeitplan nichts, bis du ihn korrigierst.

Der Zeitplan läuft nur im Server-Modus und wartet zuerst, bis ein laufendes Container-Update fertig ist. Mit `DOZZLE_AUTO_CLEANUP` oder `DOZZLE_AUTO_CLEANUP_TIME` legst du Modus und Uhrzeit fest; das Popover zeigt sie nur noch an, einschließlich der Arten, die gelöscht werden. Ändere die Arten über `autoPruneKinds` in `dozzle.yml`.

## Wann der Wert aktualisiert wird

Docker speichert diese Werte nirgends. Es ermittelt sie bei jeder Anfrage, indem es die Dateien durchläuft, deshalb fragt Dozzle selten.

Die beschreibbare Schicht wird gemessen:

- einmal für jeden Container, kurz nachdem Dozzle gestartet ist
- noch einmal, wenn ein Container stoppt, weil sich seine Schicht danach nicht mehr ändern kann
- bei einem laufenden Container, nachdem er etwa 100 MB geschrieben hat, oder alle 5 Minuten, wenn er überhaupt etwas geschrieben hat

Volumes werden direkt nach diesem ersten Durchgang gemessen, danach höchstens alle 20 Minuten. Docker kann nur alle Volumes auf einmal messen, deshalb durchläuft jede Aktualisierung jedes Volume auf dem Host. Ein Container, der dazwischen erstellt wird, zeigt seine Volumes bei der nächsten Aktualisierung.

Alles nach dem ersten Durchgang passiert nur, solange jemand Dozzle geöffnet hat. Ein Container zeigt `–`, bis er zum ersten Mal gemessen wurde.

## Einschränkungen

- Unter Kubernetes braucht die Spalte die Berechtigung `nodes/stats`, siehe [Netzwerk und Festplatte](/de/guide/k8s#netzwerk-und-festplatte).
- Volumes eines Plugin-Treibers können meist keine Größe melden und werden weggelassen.
- Ein [Agent](/de/guide/agent) misst seine eigenen Container. Ein Agent, der älter ist als das Dozzle, an das er meldet, sendet keine Größen, und seine Container zeigen `–`.
