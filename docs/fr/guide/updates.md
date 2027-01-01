---
title: Mises à jour des conteneurs
description: Comment Dozzle détecte les images plus récentes de vos conteneurs Docker et les met à jour à la main ou selon un planning, avec restauration automatique et nettoyage des anciennes images.
sourceHash: ab12e5c1e7cc
---

# Mises à jour des conteneurs

Dozzle vérifie si vos conteneurs ont des images plus récentes et les met à jour : un par un depuis la page de l'application, plusieurs à la fois depuis la page d'accueil, ou selon un planning. La vérification fonctionne sans configuration. La mise à jour nécessite d'activer les [actions](/fr/guide/actions).

Chaque mise à jour est surveillée, et l'ancien conteneur revient si le nouveau ne reste pas en marche. Vous venez de Watchtower ? Consultez [Passer de Watchtower à Dozzle](/fr/guide/moving-from-watchtower).

## Comment se déroule une mise à jour {#how-an-update-works}

L'ancien conteneur est conservé, renommé, jusqu'à ce que le nouveau ait tourné 10 secondes sans redémarrer et se soit déclaré sain si son image a un healthcheck. Si le nouveau conteneur ne démarre pas, s'arrête, redémarre ou devient non sain, Dozzle le supprime et remet l'ancien en place, et la mise à jour indique **restauré** avec la raison. Le nouveau conteneur reçoit le label `dev.dozzle.previous-image` avec l'id de l'image qu'il remplace, et `dev.dozzle.previous-ref` avec le digest `repo@sha256:…` de cette image (absent pour les images construites localement). Un conteneur arrêté n'est jamais mis à jour, car il peut être arrêté exprès. Une image plus récente reste signalée, mais **Mettre à jour** n'est pas proposé, le planning l'ignore, et une mise à jour demandée malgré tout, depuis Dozzle Cloud par exemple, est refusée avec « Démarrez d'abord le conteneur ». Une fois démarré, il peut être mis à jour.

### Conteneurs lents à démarrer {#slow-starting-containers}

Dozzle attend un healthcheck aussi longtemps que le healthcheck lui-même en a besoin pour trancher : sa `start_period`, puis `retries + 1` vérifications de `interval` plus `timeout` chacune, jamais moins de 3 minutes ni plus de 10. Avec les valeurs par défaut de Docker, cela fait 4 minutes. Un conteneur qui met du temps à démarrer devrait définir `start_period`, pour que Docker ne le déclare pas unhealthy pendant qu'il charge encore, et Dozzle attend alors aussi longtemps.

Pour choisir vous-même l'attente, ou attendre plus de 10 minutes, ajoutez au conteneur le label `dev.dozzle.update.health-timeout` avec une durée comme `15m`. Le label ne compte que s'il est défini sur le conteneur. Celui qui vient de l'image est ignoré. Les rollbacks attendent de la même façon, tout comme les [agents distants](/fr/guide/agent) à partir de cette version.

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

## Vérification des mises à jour {#update-checking}

Dozzle vérifie si l'image que fait tourner un conteneur est toujours celle que sert son registre. En cas de différence, la page de l'application l'indique à côté de la version, et la page d'accueil liste l'application sous **Mises à jour en attente**.

La vérification demande au registre l'empreinte du tag à partir duquel le conteneur a été créé, et la compare à celle de l'image réellement en cours d'exécution. Elle le fait avec une requête `HEAD` sur le manifeste de l'image, donc aucune couche n'est téléchargée et cela ne compte pas dans les limites de téléchargement de Docker Hub. Les réponses sont mises en cache six heures, et une même image n'est interrogée qu'une seule fois, quel que soit le nombre de conteneurs ou d'hôtes qui l'utilisent.

Comme la comparaison porte sur ce que le conteneur _exécute_, un conteneur reste obsolète jusqu'à sa recréation, même si une image plus récente a déjà été téléchargée sur l'hôte.

### Quel tag est suivi {#which-tag-is-followed}

Dozzle ne suit jamais que le tag exact de la référence d'image du conteneur, comme le fait Watchtower. Il ne regarde jamais les autres tags et ne compare pas de numéros de version, donc une mise à jour signifie toujours « ce tag pointe maintenant vers une autre image », et mettre à jour récupère de nouveau ce même tag. Le tag que vous choisissez décide jusqu'où un conteneur peut aller :

| Référence d'image                            | Ce qu'apporte une mise à jour                                                             |
| -------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `nginx:latest`                               | Ce que l'éditeur appelle latest, y compris une nouvelle version majeure                   |
| `postgres:18`                                | Les nouvelles versions 18.x, si l'éditeur fait avancer le tag `18`                        |
| `postgres:18.1`                              | Les correctifs et reconstructions de 18.1, si l'éditeur déplace ce tag                    |
| `linuxserver/speedtest-tracker:1.15.0`       | Uniquement les reconstructions de 1.15.0 (par exemple de `1.15.0-ls175` à `1.15.0-ls176`) |
| `linuxserver/speedtest-tracker:1.15.0-ls176` | Rien, sauf si l'éditeur republie exactement ce tag                                        |
| `postgres:18@sha256:…`                       | Rien. Une référence figée sur une empreinte n'est [pas vérifiée](#what-cannot-be-checked) |

Pour rester sur une version mineure, l'éditeur doit publier un tag pour celle-ci. S'il ne publie que des versions complètes, figez-en une et changez-la vous-même quand vous voulez avancer. Un tag peut aussi être reconstruit sur place, souvent pour une image de base corrigée, donc une mise à jour peut porter le même numéro de version qu'avant.

La vérification est indépendante des actions. Savoir qu'un conteneur est obsolète est utile, que Dozzle ait le droit d'y faire quelque chose ou non, donc l'avertissement apparaît même si `DOZZLE_ENABLE_ACTIONS` est désactivé. Seul le bouton `Update` nécessite les actions.

### Mettre à jour vers une version {#updating-to-a-version}

**Mettre à jour vers une version**, dans le menu d'un conteneur, le fait passer à un autre tag de la même image, plus récent ou plus ancien. La fenêtre affiche d'abord le tag actuel et liste ceux du registre, filtrés au fil de la saisie. Une fois modifié, Dozzle télécharge ce tag et remplace le conteneur [comme pour toute mise à jour](#how-an-update-works), en remettant l'ancien si le nouveau ne reste pas démarré. Le conteneur suit ensuite le nouveau tag. Si Dozzle Cloud est lié, vous pouvez aussi le demander dans son chat.

Dozzle ne modifie pas le fichier à partir duquel le conteneur a été créé. Changez-y aussi le tag, sinon le prochain `docker compose up` reviendra à l'ancien. Sur Swarm, tout le service change de tag, avec tous ses réplicas, et Swarm le déploie selon les paramètres de mise à jour du service ; un `docker stack deploy` ultérieur revient au tag du fichier de stack. Dozzle lui-même et ses agents peuvent aussi changer de tag de cette façon, mais une version plus ancienne ne pourra peut-être plus être changée depuis Dozzle, seulement sur le serveur. Kubernetes ne le permet pas, ni un Dozzle exécuté dans Podman pour son propre conteneur, et un [agent distant](/fr/guide/agent) doit exécuter une version qui le prend en charge.

### Notes de version {#release-notes}

Quand une mise à jour est disponible, Dozzle affiche un lien vers les notes de version de l'image, pour vérifier les changements incompatibles avant de mettre à jour. Le lien vient des labels que l'image porte déjà : un dépôt GitHub dans `org.opencontainers.image.source` (ou l'ancien `org.label-schema.vcs-url`) mène à la page des releases de ce dépôt. Beaucoup d'images publiées le définissent, mais la plupart des images officielles de Docker Hub comme `nginx` et `postgres` ne le font pas, et certaines pointent vers un dépôt de packaging plutôt que vers l'application.

Pour définir ou corriger le lien, ajoutez au conteneur un label avec n'importe quelle URL `http` ou `https` :

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18
    labels:
      dev.dozzle.releases: https://www.postgresql.org/docs/release/
```

### Désactiver la vérification

`DOZZLE_IMAGE_CHECK_MODE` contrôle si Dozzle contacte les registres.

| Valeur      | Comportement                                                                          |
| ----------- | ------------------------------------------------------------------------------------- |
| `automatic` | Vérifie en arrière-plan lorsqu'un conteneur est consulté.                             |
| `manual`    | Ne vérifie jamais de lui-même. Le menu propose une action « Check for updates ».      |
| `off`       | La fonctionnalité disparaît. Aucun endpoint n'est enregistré et aucune requête faite. |

Sa valeur par défaut est celle de `DOZZLE_RELEASE_CHECK_MODE` : si vous avez déjà indiqué à Dozzle de ne pas récupérer les versions automatiquement, il ne vérifiera pas non plus les images automatiquement.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOZZLE_IMAGE_CHECK_MODE: off
```

Pour ne plus vérifier un seul conteneur, par exemple un conteneur volontairement figé sur une version, ajoutez-lui ce label. Il sort aussi du [planning de mise à jour automatique](#auto-updating-containers).

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18-alpine
    labels:
      dev.dozzle.update: off
```

Une notification peut aussi être affichée quand une mise à jour est trouvée. Elle est désactivée par défaut et se trouve dans les paramètres.

### Ce qui ne peut pas être vérifié {#what-cannot-be-checked}

Certains conteneurs n'ont rien à comparer, et Dozzle reste silencieux plutôt que de deviner :

- Les images construites localement, qui n'ont pas d'empreinte de registre
- Les références figées sur une empreinte, qui ne peuvent pas changer. Swarm ajoute un digest à chaque image qu'il déploie, donc un service déployé avec `nginx:latest` suit toujours son tag. Un digest dans le fichier de stack lui-même compte comme épinglé.
- Les registres privés pour lesquels Dozzle n'a pas d'[identifiants](#private-registries). Dans Kubernetes, cela inclut les images récupérées avec `imagePullSecrets`, tant que le même secret n'est pas monté.

### Kubernetes

En mode Kubernetes, la vérification compare le digest enregistré dans le statut du pod avec celui du registre. Elle fonctionne donc sur les clusters containerd comme k3s, EKS et GKE sans permission supplémentaire. La notification est purement informative et n'est jamais accompagnée d'un bouton `Update`, car l'image d'un pod appartient à son workload. Pour un tag mouvant comme `:latest` avec `imagePullPolicy: Always`, un [redémarrage progressif](/fr/guide/k8s#rollout-restart) récupère la nouvelle image. Tout le reste passe par une modification de la spec du workload. **Mises à jour en attente** et le panneau des mises à jour ne s'affichent pas en mode Kubernetes.

### Mettre à jour Dozzle lui-même

L'action `Update` sur le propre conteneur de Dozzle met Dozzle à jour sur place. Elle récupère la nouvelle image et confie le remplacement à un conteneur auxiliaire éphémère, donc Dozzle disparaît quelques secondes et revient dans la nouvelle version avec la même configuration et les mêmes volumes. Elle peut aussi être planifiée. Consultez [Comment Dozzle se met à jour lui-même](/fr/guide/setup-wizard#self-update) pour savoir ce qui est conservé et quelles installations ne sont pas prises en charge. Faire tourner Dozzle en service Swarm le met à jour via l'orchestrateur. Les agents Dozzle sur les autres hôtes sont des conteneurs ordinaires et se mettent à jour comme n'importe lequel.

## Registres privés {#private-registries}

Dozzle vérifie et met à jour les images de registres privés avec les identifiants d'un `config.json` Docker, le fichier écrit par `docker login` et lu par Watchtower. Être connecté sur l'hôte ne suffit pas. Dozzle tourne dans un conteneur et le daemon Docker ne lit pas ce fichier, il faut donc le monter :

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

`DOCKER_CONFIG` indique le répertoire qui contient `config.json`. Sans cette variable, Dozzle cherche `/config.json`, donc un montage Watchtower `~/.docker/config.json:/config.json` fonctionne aussi. Préférez le répertoire : `docker login` remplace le fichier, et le montage d'un seul fichier continue d'afficher l'ancien. Les changements sont pris en compte sans redémarrage.

Pour séparer ces identifiants des vôtres, écrivez un fichier réservé à Dozzle, idéalement avec un jeton d'accès en lecture seule. Pour Docker Hub, la clé est `https://index.docker.io/v1/`. La valeur de `auth` s'obtient ainsi :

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

Des identifiants ne sont envoyés qu'au registre sous lequel ils figurent. Si le registre les refuse, Dozzle réessaie sans eux, donc des identifiants expirés ne cassent pas les images publiques. Les services Swarm font exception, voir plus bas.

### Où placer le fichier

Le fichier est lu là où ont lieu la vérification et le pull : avec des [agents](/fr/guide/agent), chaque agent a donc besoin de sa propre copie, montée de la même façon. Avec des [hôtes distants](/fr/guide/remote-hosts), Dozzle lit sa propre copie et envoie les identifiants au daemon distant lors du pull.

En [mode Swarm](/fr/guide/swarm-mode), un secret atteint chaque nœud. Créez-le avec `docker secret create registry_login ~/.docker/config.json`. Les mises à jour de service transmettent les identifiants au manager, comme `docker service update --with-registry-auth`. Les nœuds tirent ensuite l'image avec eux et ne réessaient pas sans, donc des identifiants refusés font échouer la mise à jour même pour une image publique : supprimez une entrée expirée plutôt que de la laisser. Un secret ne peut pas être modifié, donc de nouveaux identifiants demandent un nouveau secret et un redéploiement.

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

Dans [Kubernetes](/fr/guide/k8s), montez le secret que vos `imagePullSecrets` utilisent déjà. Il doit se trouver dans le namespace de Dozzle, copiez-le donc si vos applications tournent dans un autre. Dozzle ne le lit que pour la vérification et n'a besoin d'aucune permission supplémentaire :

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

### Ce qui n'est pas pris en charge

- Les credential helpers (`credsStore` et `credHelpers`), y compris le trousseau de Docker Desktop. L'image Dozzle n'en contient aucun et journalise un avertissement quand une configuration en dépend. Écrivez plutôt un fichier avec une entrée `auth`.
- Les identifiants qui expirent d'eux-mêmes, comme les jetons Amazon ECR, car rien ne les renouvelle.
- Les identity tokens (`identitytoken` dans `config.json`).
- `REPO_USER` et `REPO_PASS` de Watchtower, qui enverraient les mêmes identifiants à tous les registres.

## Mettre à jour plusieurs conteneurs à la fois

La page d'accueil vérifie tous les conteneurs en une seule passe. Les applications qui ont une image plus récente figurent sous **Mises à jour en attente**, avec la version en cours et la nouvelle. Elles reçoivent aussi un petit anneau à côté de leur nom dans la liste des applications. Quand les actions sont activées, **Mettre à jour** à côté d'une application met à jour toutes ses copies. **Tout mettre à jour** et l'anneau ouvrent le panneau des mises à jour, qui liste tous les conteneurs disposant d'une image plus récente, tous sélectionnés. Décochez ceux que vous voulez laisser tels quels, puis appuyez sur **Mettre à jour**.

Les hôtes se mettent à jour en parallèle, et chaque hôte met à jour un conteneur à la fois, pour qu'aucun démon n'ait à récupérer une douzaine d'images en même temps. Le panneau montre chaque conteneur passer par les étapes de récupération, de recréation puis de mise à jour terminée, et l'échec d'un conteneur n'arrête pas les autres. La mise à jour s'exécute sur le serveur, donc fermer l'onglet ne l'interrompt pas. Rouvrir le panneau reprend là où elle en est.

Si le propre conteneur de Dozzle figure dans la liste, il passe toujours en dernier, car le mettre à jour redémarre Dozzle.

Avec `DOZZLE_IMAGE_CHECK_MODE=manual`, rien n'est listé tant que vous n'avez pas appuyé sur **Rechercher des mises à jour** au-dessus de la liste des applications. Quand les actions sont désactivées, la page d'accueil liste toujours les mises à jour, sans les boutons pour les installer.

## Mise à jour automatique des conteneurs {#auto-updating-containers}

Dozzle peut mettre à jour des conteneurs selon un planning. Cela se règle dans **Paramètres → Mises à jour** :

- **Quand :** désactivé, tous les jours ou chaque semaine le dimanche, à une heure donnée. Équivalent à `DOZZLE_AUTO_UPDATE` et `DOZZLE_AUTO_UPDATE_TIME`.
- **Quels conteneurs :** **Dozzle seulement**, **Conteneurs avec label** (par défaut) ou **Tout**. Dozzle lui-même suit le planning dans les trois cas. Équivalent à `DOZZLE_UPDATE_CONTAINERS` (`off`, `labelled` ou `all`).
- **Attendre avant de mettre à jour :** désactivé (par défaut), 3 jours ou 7 jours. Consultez [attendre avant de mettre à jour](#waiting-before-updating). Équivalent à `DOZZLE_AUTO_UPDATE_DELAY`, en jours.

Un label sur le conteneur décide du reste :

| `dev.dozzle.update` | Ce qui se passe                                                                                                                   |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `auto`              | Mis à jour selon le planning, sauf si **Quels conteneurs** vaut **Dozzle seulement**                                              |
| _(aucun label)_     | Mis à jour selon le planning avec **Tout**. Sinon vérifié et affiché comme mise à jour, que vous appliquez vous-même              |
| `check`             | Vérifié et affiché comme mise à jour, jamais mis à jour par Dozzle. Mettez-le à jour vous-même, par exemple avec `docker compose` |
| `off`               | Jamais vérifié, jamais mis à jour                                                                                                 |

```yaml
services:
  app:
    image: ghcr.io/example/app:latest
    labels:
      dev.dozzle.update: auto
```

Les anciens labels fonctionnent toujours : `dev.dozzle.auto-update=true` est lu comme `auto`, et `dev.dozzle.update-check=false` comme `off`.

À l'heure prévue, Dozzle compare chaque conteneur du planning à son registre et ne met à jour que ceux qui ont une image plus récente, Dozzle lui-même en dernier. Chaque mise à jour est l'échange sûr décrit plus haut : si le nouveau conteneur ne reste pas en marche, l'ancien est remis en place. Les conteneurs arrêtés ou en mauvaise santé, ceux que Dozzle [ne peut pas vérifier](#ce-qui-ne-peut-pas-etre-verifie) et ceux qui ont été [restaurés](#rolling-back) depuis l'image proposée sont ignorés. **Paramètres → Mises à jour** liste les conteneurs que la prochaine exécution mettra à jour.

Avec **Tout**, une base de données sur un tag flottant comme `postgres:latest` peut passer à une version majeure dont elle ne sait pas lire les fichiers de données. Choisir **Tout** liste les conteneurs qui gardent des données dans des volumes nommés. Ajoutez-leur le label `dev.dozzle.update: off` pour les exclure.

**Quels conteneurs** est enregistré dans [`dozzle.yml`](/fr/guide/setup-wizard#dozzle-yml) sous `updateContainers`, donc le modifier depuis l'interface nécessite `/data` sur un volume. La mise à jour automatique fonctionne en mode serveur, y compris pour les conteneurs des [agents distants](/fr/guide/agent), et nécessite les actions. Vous venez de Watchtower ? Consultez [Passer de Watchtower à Dozzle](/fr/guide/moving-from-watchtower).

### Attendre avant de mettre à jour {#waiting-before-updating}

Une version défectueuse est souvent repérée et retirée en quelques jours. Quand **Attendre avant de mettre à jour** est réglé, le planning laisse de côté une image plus récente jusqu'à ce que Dozzle la connaisse depuis ce nombre de jours. **Paramètres → Mises à jour** indique combien de temps chaque conteneur attend encore. La mise à jour de Dozzle lui-même attend aussi.

- L'attente commence quand une exécution planifiée, le tableau de bord ou **Paramètres → Mises à jour** trouve l'image pour la première fois. La date de construction inscrite dans l'image ne compte pas, car elle est fixée par la personne qui l'a construite. Rien n'est compté tant que l'attente est désactivée.
- Une image plus récente lance sa propre attente. Un tag reconstruit tous les jours ne passe jamais une attente de 3 jours, donc laissez l'attente désactivée ou mettez à jour ce conteneur vous-même.
- Avec un planning hebdomadaire, une mise à jour est installée le premier dimanche qui suit la fin de son attente.
- Une mise à jour lancée à la main n'attend jamais, donc un correctif de sécurité peut être installé tout de suite.

Dozzle garde le suivi dans `auto-update-seen.json`, dans `/data`. Sans volume à cet endroit, toutes les attentes recommencent quand Dozzle est recréé.

## Nettoyer les anciennes images {#cleaning-up-old-images}

Chaque mise à jour laisse sur l'hôte l'image qu'elle remplace, donc Dozzle supprime les anciennes images après une mise à jour, comme le `--cleanup` de Watchtower. Le nettoyage a toujours lieu, pour toutes les mises à jour : planifiées, lancées depuis l'action `Update` d'un conteneur ou depuis le panneau des mises à jour. Il n'y a rien à activer.

Dozzle garde l'image sur laquelle le conteneur tournait jusque-là, pour qu'il puisse encore y revenir, et supprime celle d'avant. Une mise à jour de 1.4.1 vers 1.4.2 supprime 1.4.0 et garde 1.4.1, donc chaque conteneur garde au plus une image de réserve. Une image qui porte encore son propre tag n'est jamais supprimée : [passer d'une version à une autre](#updating-to-a-version) laisse donc les précédentes sur le disque. Dozzle lit l'image à supprimer dans le label `dev.dozzle.previous-image` de l'ancien conteneur, donc la première mise à jour d'un conteneur ne supprime rien.

Le nettoyage n'a lieu qu'une fois la mise à jour aboutie et l'ancien conteneur supprimé. Une mise à jour restaurée ne supprime rien. Dozzle ne supprime qu'une image sans tag qu'aucun conteneur n'utilise : une image qui a encore un tag, par exemple une image que vous avez téléchargée ou construite vous-même, est conservée, et la suppression n'est pas forcée, donc Docker refuse tant qu'un autre conteneur, démarré ou arrêté, l'utilise encore. Un refus ne fait jamais échouer la mise à jour.

Les conteneurs sur des [agents distants](/fr/guide/agent) sont nettoyés de la même façon, tout comme le propre conteneur de Dozzle : le conteneur auxiliaire de la [mise à jour automatique](/fr/guide/setup-wizard#self-update) supprime l'image d'avant la précédente une fois que le nouveau Dozzle reste en marche. Les services Swarm, y compris Dozzle lorsqu'il tourne comme service Swarm, ne sont pas nettoyés, car chaque nœud garde ses propres images et Swarm élague lui-même son historique de tâches.

## Restaurer la version précédente <CloudBadge /> {#rolling-back}

Annuler une mise à jour est une fonctionnalité de [Dozzle Cloud](/fr/guide/dozzle-cloud). Dozzle Cloud surveille chaque mise à jour faite par le planning et, quand la nouvelle version commence à échouer, propose de revenir en arrière. Dozzle remet alors le conteneur sur l'image qu'il exécutait avant, celle que nomme son label `dev.dozzle.previous-image`, de la même façon qu'une mise à jour : le conteneur actuel est conservé jusqu'à ce que l'image précédente reste en marche, et remis en place sinon. Les réglages et les volumes ne changent pas. Rien n'est téléchargé : si l'image précédente n'est plus sur l'hôte, la restauration échoue et le conteneur reste tel quel.

Le conteneur restauré porte le label `dev.dozzle.rolled-back-from` avec l'image qu'il a quittée, et le planning de mise à jour automatique le laisse de côté jusqu'à ce que son tag pointe vers une image plus récente. Une fois la restauration stable, l'image quittée est [nettoyée](#cleaning-up-old-images) comme toute ancienne image, donc supprimée seulement quand plus aucun tag ne pointe vers elle.

La restauration fonctionne pour les conteneurs autonomes, y compris ceux des [agents distants](/fr/guide/agent). Elle n'est pas disponible pour les services Swarm, Kubernetes ni le conteneur de Dozzle lui-même.

## Les mises à jour dans les logs

Le log d'une application continue quand son conteneur est remplacé, et un repère montre où commence le nouveau. Si c'est Dozzle qui a fait la mise à jour, selon le planning, depuis l'interface de Dozzle ou depuis Dozzle Cloud, le repère indique l'image de départ et d'arrivée et ce qui l'a lancée, et la bande du volume de logs au-dessus du log a une marque au même moment. Une mise à jour annulée est aussi repérée. Dozzle garde ses mises à jour récentes en mémoire, donc le repère disparaît après un redémarrage de Dozzle. Un conteneur remplacé autrement, par exemple avec `docker compose up`, affiche **Conteneur remplacé** à la place.

<CloudBadge /> Avec Dozzle Cloud relié, le repère montre aussi l'avis de Dozzle Cloud sur la mise à jour, avec un lien vers celle-ci. Les restaurations sont aussi repérées, et les repères des mises à jour planifiées et des restaurations reviennent après un redémarrage.
