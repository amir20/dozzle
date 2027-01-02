---
title: Utilisation du disque par conteneur
description: Comment Dozzle mesure l'espace disque de chaque conteneur Docker et de ses volumes, ce qui n'est pas compté, et comment supprimer les images, volumes et caches de build inutilisés.
sourceHash: 108315543cae
---

# Utilisation du disque par conteneur

La colonne **Disque** de la liste des applications de la page d'accueil indique l'espace disque occupé par chaque application, qu'elle tourne ou soit arrêtée. Elle additionne deux choses que Docker sait mesurer : ce que les conteneurs de l'application ont écrit dans leur propre système de fichiers, et les volumes Docker qu'ils montent. Les copies d'une application sont additionnées. Survolez la valeur pour voir chaque partie.

Les tailles sont en unités binaires, si bien que le `20.5kB` de Docker apparaît ici comme `20 KB`.

## Ce qui est compté

- **La couche inscriptible** : tout fichier qu'un conteneur crée ou modifie en dehors de ses montages, comme des fichiers temporaires, des caches ou des paquets installés après son démarrage. C'est la première valeur de la colonne `SIZE` de `docker ps -s`.
- **Les volumes**, nommés ou anonymes, que le conteneur monte. Ce sont les tailles que liste `docker system df -v`. Un volume partagé par les copies d'une même application compte une fois. Un volume partagé par des applications différentes compte pour chacune d'elles, et l'info-bulle indique qu'il est partagé.

Ne sont pas comptés :

- **Les bind mounts**, comme `./data:/var/lib/postgresql/data`
- **L'image** sur laquelle tourne le conteneur, partagée par tous les conteneurs de cette image
- **Le fichier de log de Docker** pour ce conteneur
- **Les volumes qu'aucun conteneur n'utilise**, puisqu'ils n'ont pas de ligne où apparaître. Ils comptent à la place dans l'[espace récupérable](#espace-recuperable) de l'hôte.

## Bind mounts

Docker ne sait rien du contenu d'un dossier de l'hôte monté en bind mount, et le mesurer oblige à parcourir chacun de ses fichiers, ce que Dozzle ne fait pas. Une base de données qui garde ses données dans un bind mount affiche ici quelques Ko même si elle contient plusieurs Go. Pour en mesurer un, lancez ceci sur l'hôte :

```sh
du -sh /data/postgres
```

Pour surveiller le disque sur lequel se trouvent ces dossiers, montez-le sur la carte de l'hôte comme décrit dans [Métriques de l'hôte](/fr/guide/host-metrics#plus-de-disques).

## Espace récupérable

La carte de l'hôte affiche **Récupérable** à côté de son indicateur de disque : l'espace occupé par ce qu'aucun conteneur n'utilise, le même total que la colonne `RECLAIMABLE` de `docker system df`. Survolez-le pour voir la part des images inutilisées, des volumes inutilisés, des conteneurs arrêtés et du cache de build. Il est actualisé en même temps que les volumes, donc au plus toutes les 20 minutes.

### Faire le ménage

Avec les [actions](/fr/guide/actions) activées, la même fenêtre peut supprimer ce qu'elle liste. Cochez les types à supprimer et cliquez sur **Nettoyer**. Dozzle indique exactement ce qui va partir et demande confirmation avant toute suppression, puis mesure de nouveau l'hôte pour que les chiffres se mettent à jour aussitôt.

Chaque type lance le prune correspondant :

- **Images inutilisées** : `docker image prune -a`. Une stack arrêtée retélécharge ses images à son prochain démarrage.
- **Volumes inutilisés** : `docker volume prune -a`, qui supprime aussi les volumes nommés. Ils sont décochés au départ et demandent une seconde confirmation, car un volume qu'aucun conteneur n'utilise en ce moment peut tout de même contenir la base de données d'un conteneur supprimé le temps d'un redéploiement.
- **Conteneurs arrêtés** : `docker container prune`, sauf les conteneurs portant le label `dev.dozzle.keep=true`
- **Cache de build** : `docker builder prune -a`

Un [agent](/fr/guide/agent) plus ancien que le Dozzle auquel il se rattache ne peut pas faire le ménage, et la fenêtre le signale.

### Planifié

Sous **Nettoyer automatiquement**, en bas de la même fenêtre, choisissez quotidien ou hebdomadaire (dimanche) et une heure dans le fuseau horaire du serveur. C'est désactivé par défaut. Cochez les types à supprimer sur chaque hôte connecté quand la planification s'exécute : images inutilisées, conteneurs arrêtés et cache de build. Les volumes inutilisés ne font pas partie de la planification ; supprimez-les dans la fenêtre d'espace récupérable ci-dessus si besoin. Par défaut, les trois types sont activés. La même planification se trouve dans **Réglages → Mises à jour**. La fenêtre indique ce que le dernier passage a libéré.

Un conteneur que vous laissez arrêté exprès, par exemple un conteneur que vous ne démarrez qu'à une heure précise, partirait si vous incluez les conteneurs arrêtés. Ajoutez-lui le label `dev.dozzle.keep=true` et aucun nettoyage ne le supprime, qu'il soit manuel ou planifié. Son image est conservée elle aussi, puisque le conteneur l'utilise encore, et aucun des deux ne compte dans l'espace récupérable.

```yaml
services:
  backup:
    image: restic/restic
    labels:
      dev.dozzle.keep: "true"
```

La planification et les types supprimés sont enregistrés dans `dozzle.yml` à côté des réglages de [mise à jour automatique](/fr/guide/updates#auto-updating-containers) et s'appliquent sans redémarrage :

```yaml
autoPrune: weekly
autoPruneTime: "04:00"
autoPruneKinds:
  images: true
  buildCache: true
  containers: true
```

Un type absent de `autoPruneKinds` reste activé. Mettez-le à `false` pour l'exclure du nettoyage. Si un nom est inconnu de Dozzle, comme `container`, la planification ne supprime rien tant que vous ne l'avez pas corrigé.

La planification ne tourne qu'en mode serveur, et attend d'abord la fin de toute mise à jour de conteneur en cours. Définir `DOZZLE_AUTO_CLEANUP` ou `DOZZLE_AUTO_CLEANUP_TIME` fixe le mode et l'heure dans l'interface ; la fenêtre les affiche en lecture seule, y compris les types supprimés. Modifiez les types dans `autoPruneKinds` de `dozzle.yml`.

## Quand la valeur est mise à jour

Docker ne conserve ces valeurs nulle part. Il les calcule en parcourant les fichiers à chaque demande, donc Dozzle les demande rarement.

La couche inscriptible est mesurée :

- une fois pour chaque conteneur, peu après le démarrage de Dozzle
- une fois de plus quand un conteneur s'arrête, puisque sa couche ne peut plus changer ensuite
- pour un conteneur en cours d'exécution, après qu'il a écrit environ 100 Mo, ou toutes les 5 minutes s'il a écrit quoi que ce soit

Les volumes sont mesurés juste après ce premier passage, puis au plus toutes les 20 minutes. Docker ne sait mesurer que tous les volumes à la fois, donc chaque actualisation parcourt chaque volume de l'hôte. Un conteneur créé entre-temps affiche ses volumes à l'actualisation suivante.

Tout ce qui suit le premier passage n'a lieu que tant que quelqu'un a Dozzle ouvert. Un conteneur affiche `–` jusqu'à sa première mesure.

## Limites

- Sur Kubernetes, la colonne a besoin de la permission `nodes/stats`, voir [Réseau et disque](/fr/guide/k8s#reseau-et-disque).
- Les volumes d'un pilote de plugin ne savent généralement pas indiquer leur taille et sont ignorés.
- Un [agent](/fr/guide/agent) mesure ses propres conteneurs. Un agent plus ancien que le Dozzle auquel il se rapporte n'envoie pas de tailles, et ses conteneurs affichent `–`.
