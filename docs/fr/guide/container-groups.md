---
title: Groupes de conteneurs
description: Comment Dozzle regroupe les conteneurs Docker par stack ou service Swarm, et comment créer vos propres groupes avec le label dev.dozzle.group, y compris sur Kubernetes.
sourceHash: 37ee8e4365a3
---

# Groupes de conteneurs

Dozzle regroupe automatiquement les conteneurs selon leur nom de stack ou de service. Vous pouvez aussi créer vos propres groupes à l'aide de labels.

## Applications {#apps}

Les copies d'un service forment une seule application. Une application a une ligne dans la barre latérale et sur la page d'accueil, une page avec les lignes de toutes ses copies, et une adresse qui reste la même quand un conteneur est remplacé.

| Application            | Adresse                           |
| ---------------------- | --------------------------------- |
| Service Compose        | `/app/<host>/<project>/<service>` |
| Conteneur sans Compose | `/app/<host>/<container>`         |
| Service Swarm          | `/app/swarm/<stack>/<service>`    |
| Workload Kubernetes    | `/app/k8s/<namespace>/<workload>` |

`<host>` est le nom de l'hôte, ou son ID quand deux hôtes portent le même nom. Un service Swarm sans stack se trouve à `/app/swarm/<service>`. Dans un pod avec plusieurs conteneurs, chacun est une application à part, et le nom du conteneur est ajouté à l'adresse.

## Groupes par défaut

En mode hôte, les conteneurs sont regroupés par défaut selon leur nom de stack. Si le label `com.docker.swarm.service.name` est présent, Dozzle active automatiquement un « mode Swarm » où tous les conteneurs partageant le même nom de service sont réunis.

## Groupes personnalisés

Vous pouvez également créer des groupes personnalisés en ajoutant un label à votre conteneur. Le label est `dev.dozzle.group` et sa valeur est le nom du groupe. Tous les conteneurs portant le même nom de groupe sont réunis dans l'interface. Par exemple, avec un groupe nommé `myapp`, tous les conteneurs ayant le label `dev.dozzle.group=myapp` seront regroupés.

Voici un exemple avec Docker Compose ou la CLI Docker :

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

En mode Kubernetes, la barre latérale regroupe les pods par namespace et par propriétaire. Un label ou une annotation `dev.dozzle.group` sur le modèle de pod ajoute en plus tous les conteneurs du pod à un groupe personnalisé. Un label et une annotation se comportent de la même façon, donc utilisez une annotation si le nom du groupe contient des espaces. Si les deux sont définis, l'annotation l'emporte.

```yaml [deployment.yaml]
spec:
  template:
    metadata:
      labels:
        dev.dozzle.group: myapp
```
