---
title: Noms de conteneurs
description: Remplacez le nom que Dozzle affiche pour un conteneur Docker avec le label dev.dozzle.name, et découvrez comment sont nommés les pods Kubernetes et les déploiements Coolify.
sourceHash: 537cd7562384
---

# Noms de conteneurs

Par défaut, Dozzle récupère les noms des conteneurs directement depuis Docker. C'est généralement suffisant, car ces noms peuvent être personnalisés avec l'option `--name` de `docker run` ou via le champ `container_name` des services Docker Compose.

## Noms personnalisés

Lorsqu'il n'est pas possible de modifier le nom du conteneur lui-même, vous pouvez le remplacer en ajoutant le label `dev.dozzle.name` à votre conteneur.

Voici un exemple avec Docker Compose ou la CLI Docker :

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

Dans la barre latérale, c'est l'application qui est épinglée, pas un conteneur en particulier. Un service Compose, un service Swarm ou un workload Kubernetes reste épinglé quand un redéploiement remplace ses conteneurs, par exemple `app-web-1` qui devient `app-web-2`, avec toutes ses copies. Tout autre conteneur est épinglé par son nom. Les conteneurs d'un même hôte qui partagent un nom personnalisé s'affichent comme une seule application.

## Kubernetes

En mode Kubernetes, les conteneurs sont nommés `<pod>/<container>` par défaut. Définissez `dev.dozzle.name` sur le modèle de pod pour le remplacer. Une annotation est plus adaptée, car les valeurs de label ne peuvent pas contenir d'espaces et sont limitées à 63 caractères. Si les deux sont définis, l'annotation l'emporte. Il en va de même pour tous les autres paramètres `dev.dozzle.*`, comme `dev.dozzle.url` et `dev.dozzle.icon`.

```yaml [deployment.yaml]
spec:
  template:
    metadata:
      annotations:
        dev.dozzle.name: Public API
```

Le nom s'applique à tout le pod. Les conteneurs d'initialisation gardent toujours leur propre nom en suffixe, par exemple `Public API/migrate`, tout comme chaque conteneur d'un pod qui contient plusieurs conteneurs applicatifs, par exemple `Public API/proxy`.

Les réplicas d'un même déploiement sont des copies d'une seule [application](/fr/guide/container-groups#apps), quel que soit leur nom. Elles partagent une ligne dans la barre latérale et une page, et le menu du nom les liste une par une.

## Intégration Coolify

Si vous utilisez [Coolify](https://coolify.io/), Dozzle reconnaît automatiquement ses labels comme valeurs de repli :

- `coolify.serviceName` → utilisé comme nom de conteneur si `dev.dozzle.name` n'est pas défini
- `coolify.projectName` → utilisé pour le regroupement si `dev.dozzle.group` n'est pas défini

Aucune configuration supplémentaire n'est nécessaire pour les déploiements Coolify.
