---
title: Container-Namen
description: Überschreibe mit dem Label dev.dozzle.name den Namen, den Dozzle für einen Docker-Container anzeigt, und erfahre, wie die Benennung bei Kubernetes-Pods und Coolify funktioniert.
sourceHash: 537cd7562384
---

# Container-Namen

Standardmäßig übernimmt Dozzle die Container-Namen direkt von Docker. Das reicht meistens aus, da sich diese Namen mit der Option `--name` in `docker run` oder über das Feld `container_name` in Docker-Compose-Services anpassen lassen.

## Eigene Namen

Wenn sich der Container-Name selbst nicht ändern lässt, kannst du ihn mit dem Label `dev.dozzle.name` am Container überschreiben.

Hier ein Beispiel mit Docker Compose oder der Docker CLI:

::: code-group

```sh
docker run --label dev.dozzle.name=hello hello-world
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: hello-world
    labels:
      - dev.dozzle.name=hello
```

:::

Angeheftet wird in der Seitenleiste die App, nicht ein einzelner Container. Ein Compose-Service, ein Swarm-Service oder ein Kubernetes-Workload bleibt angeheftet, wenn ein Redeploy seine Container ersetzt, zum Beispiel wenn aus `app-web-1` `app-web-2` wird, und zwar mit allen Kopien. Jeder andere Container wird über seinen Namen angeheftet. Container auf einem Host, die sich einen eigenen Namen teilen, erscheinen als eine App.

## Kubernetes

Im Kubernetes-Modus heißen Container standardmäßig `<pod>/<container>`. Setze `dev.dozzle.name` am Pod-Template, um den Namen zu überschreiben. Eine Annotation eignet sich dafür besser, da Label-Werte keine Leerzeichen enthalten dürfen und auf 63 Zeichen begrenzt sind. Sind beide gesetzt, gewinnt die Annotation. Das gilt genauso für alle anderen `dev.dozzle.*`-Einstellungen, etwa `dev.dozzle.url` und `dev.dozzle.icon`.

```yaml [deployment.yaml]
spec:
  template:
    metadata:
      annotations:
        dev.dozzle.name: Public API
```

Der Name gilt für den ganzen Pod. Init-Container behalten immer ihren eigenen Namen als Suffix, zum Beispiel `Public API/migrate`, und ebenso jeder Container in einem Pod mit mehr als einem App-Container, zum Beispiel `Public API/proxy`.

Die Replikas desselben Deployments sind Kopien einer [App](/de/guide/container-groups#apps), egal wie sie heißen. Sie teilen sich eine Zeile in der Seitenleiste und eine Seite, und das Menü am Namen listet jede von ihnen auf.

## Coolify-Integration

Wenn du [Coolify](https://coolify.io/) verwendest, erkennt Dozzle die Labels von Coolify automatisch als Rückfallwerte:

- `coolify.serviceName` → wird als Container-Name genutzt, wenn `dev.dozzle.name` nicht gesetzt ist
- `coolify.projectName` → wird zur Gruppierung genutzt, wenn `dev.dozzle.group` nicht gesetzt ist

Für Coolify-Deployments ist keine weitere Konfiguration nötig.
