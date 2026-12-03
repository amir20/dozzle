---
title: Shell-Zugriff auf Container
description: Wie du in Dozzle den Shell-Zugriff einschaltest, um dich aus dem Browser an Docker- und Kubernetes-Container anzuhängen oder Befehle darin auszuführen, und wie du ihn absicherst.
sourceHash: ef2f41ed7ef8
---

# Anhängen und Shell-Befehle ausführen

<Badge type="tip" text="Docker" />
<Badge type="tip" text="K8s" />

Dozzle kann sich an Container anhängen oder Befehle darin ausführen. Es bietet eine webbasierte Oberfläche für die Interaktion mit Docker-Containern: Du kannst dich direkt aus dem Browser an laufende Container anhängen und Befehle ausführen. Besonders nützlich ist das beim Debuggen und bei der Fehlersuche in containerisierten Anwendungen. Die Funktion ist standardmäßig **deaktiviert**, da sie ein Sicherheitsrisiko darstellen kann. Setze die Umgebungsvariable `DOZZLE_ENABLE_SHELL` auf `true`, um sie zu aktivieren.

::: code-group

```sh
docker run --volume=/var/run/docker.sock:/var/run/docker.sock -p 8080:8080 amir20/dozzle --enable-shell
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 8080:8080
    environment:
      DOZZLE_ENABLE_SHELL: true
```

:::

> [!NOTE]
> Der Shell-Zugriff sollte mit allen Container-Typen funktionieren, also mit Docker, Kubernetes und anderen Orchestrierungsplattformen.

## <Icon icon="mdi:shield-lock-outline" inline /> Sicherheit

Jeder, der die Dozzle-Oberfläche erreicht, kann eine Shell in deinen Containern öffnen, gleichbedeutend mit `docker exec`. Bevor du `--enable-shell` bei einem öffentlich erreichbaren Dozzle aktivierst, stelle eine [Authentifizierung](/de/guide/authentication) davor. Mit rollenbasierten Berechtigungen lässt sich der Shell-Zugriff auf bestimmte Benutzer beschränken.

Ohne Authentifizierung funktioniert die Shell nur, wenn du Dozzle über einen Namen öffnest, den niemand sonst registrieren kann: eine IP-Adresse, `localhost`, einen einteiligen Namen wie `nas` oder einen Namen, der auf `.local`, `.lan`, `.home.arpa`, `.internal` oder `.ts.net` (Tailscale) endet (zum Beispiel `http://192.168.1.10:8080` oder `http://dozzle.lan:8080`). Über eine öffentliche Domain wie `logs.example.com`, auch hinter einem Reverse Proxy, wird sie abgelehnt, weil eine bösartige Webseite Dozzle per DNS-Rebinding unter einer Domain erreichen kann, die ihr gehört. Aktiviere die [Authentifizierung](/de/guide/authentication), um die Shell über eine öffentliche Domain zu nutzen, oder trage die Namen, die dir gehören, in `DOZZLE_SHELL_ALLOWED_HOSTS` ein (durch Kommas getrennt, ein führender Punkt erlaubt jeden Namen darunter):

```sh
DOZZLE_SHELL_ALLOWED_HOSTS=logs.example.com,.home.example.org
```

Trage nur Namen ein, die du kontrollierst, und bedenke, dass jeder, der diese Namen erreicht, ohne Anmeldung eine Shell bekommt. Ist eine öffentliche Domain ohne vorgeschaltete Authentifizierung aus dem Internet erreichbar, aktiviere stattdessen die Authentifizierung.

Diese Regeln verhindern nur DNS-Rebinding. Ein offen erreichbares Dozzle machen sie nicht sicher: Alles, was es ins Internet stellt, etwa eine öffentliche IP oder [Tailscale Funnel](https://tailscale.com/kb/1223/funnel), braucht trotzdem Authentifizierung, bevor du die Shell einschaltest.

## <Icon icon="mdi:kubernetes" inline /> Kubernetes

Im k8s-Modus läuft der Shell-Zugriff über die Kubernetes-API statt über `docker exec`. Der Ziel-Pod muss eine ausführbare Shell enthalten (`/bin/sh`, `/bin/bash` usw.). Bei minimalen Images auf Basis von `FROM scratch` oder Distroless-Images ohne Shell ist kein Zugriff möglich.
