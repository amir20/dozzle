---
title: Container-Gruppen
description: Wie Dozzle Docker-Container nach Stack oder Swarm-Service gruppiert und wie du mit dem Label dev.dozzle.group eigene Gruppen anlegst, auch unter Kubernetes.
sourceHash: 37ee8e4365a3
---

# Container-Gruppen

Dozzle gruppiert Container automatisch anhand ihres Stack- oder Service-Namens. Zusätzlich kannst du mit Labels eigene Gruppen anlegen.

## Apps {#apps}

Die Kopien eines Service sind eine App. Eine App hat eine Zeile in der Seitenleiste und auf der Startseite, eine Seite mit den Zeilen aller Kopien und eine Adresse, die gleich bleibt, wenn ein Container ersetzt wird.

| App                    | Adresse                           |
| ---------------------- | --------------------------------- |
| Compose-Service        | `/app/<host>/<project>/<service>` |
| Container ohne Compose | `/app/<host>/<container>`         |
| Swarm-Service          | `/app/swarm/<stack>/<service>`    |
| Kubernetes-Workload    | `/app/k8s/<namespace>/<workload>` |

`<host>` ist der Name des Hosts, oder seine ID, wenn zwei Hosts gleich heißen. Ein Swarm-Service ohne Stack liegt unter `/app/swarm/<service>`. In einem Pod mit mehreren Containern ist jeder eine eigene App, und der Name des Containers wird an die Adresse angehängt.

## Standardgruppen

Im Host-Modus werden Container standardmäßig nach ihrem Stack-Namen gruppiert. Ist das Label `com.docker.swarm.service.name` vorhanden, aktiviert Dozzle automatisch einen "Swarm-Modus", in dem alle Container mit demselben Service-Namen zusammengefasst werden.

## Eigene Gruppen

Darüber hinaus kannst du eigene Gruppen erstellen, indem du deinem Container ein Label hinzufügst. Das Label heißt `dev.dozzle.group`, der Wert ist der Name der Gruppe. Alle Container mit demselben Gruppennamen werden in der Oberfläche zusammengefasst. Hast du zum Beispiel eine Gruppe `myapp`, werden alle Container mit dem Label `dev.dozzle.group=myapp` zusammengefasst.

Hier ein Beispiel mit Docker Compose oder der Docker CLI:

::: code-group

```sh
docker run --label dev.dozzle.group=myapp hello-world
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: hello-world
    labels:
      - dev.dozzle.group=myapp
```

:::

## Kubernetes

Im Kubernetes-Modus gruppiert die Seitenleiste Pods nach Namespace und Owner. Ein Label oder eine Annotation `dev.dozzle.group` am Pod-Template fügt zusätzlich alle Container des Pods einer eigenen Gruppe hinzu. Label und Annotation verhalten sich gleich, enthält der Gruppenname also Leerzeichen, nimm eine Annotation. Sind beide gesetzt, gewinnt die Annotation.

```yaml [deployment.yaml]
spec:
  template:
    metadata:
      labels:
        dev.dozzle.group: myapp
```
