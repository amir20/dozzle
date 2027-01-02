---
title: Assistant de configuration
description: Comment l'assistant de configuration de Dozzle active la connexion et les actions sur les conteneurs, et connecte Dozzle Cloud sur une nouvelle installation Docker.
sourceHash: bd90f1a9b66d
---

# Assistant de configuration

<Badge type="warning" text="Docker Only" />

Une nouvelle installation de Dozzle s'ouvre sur un court assistant de configuration : un seul écran avec les quelques réglages que la plupart des gens modifient juste après l'installation. Il peut exiger une connexion, autoriser les actions sur les conteneurs et connecter Dozzle Cloud. Tout ce qu'il enregistre peut aussi être défini par des flags ou des variables d'environnement, l'assistant est donc facultatif. Tout ce qu'il fait se trouve aussi dans les paramètres : **Sécurité** pour la connexion et les actions, et **Dozzle Cloud**.

L'assistant n'apparaît que sur une nouvelle installation en mode serveur. Les déploiements Swarm et Kubernetes ne l'affichent jamais. Leurs paramètres affichent la connexion, les actions, le shell et les hôtes en lecture seule. Vous pouvez relancer l'assistant à tout moment depuis **Paramètres → À propos**.

Pour les environnements jetables, créés et détruits souvent, définissez `DOZZLE_DISABLE_SETUP_WIZARD=true` afin que l'assistant ne s'ouvre jamais tout seul. Il reste possible de le lancer depuis **Paramètres → À propos**.

## <Icon icon="mdi:format-list-checks" inline /> Ce qu'il demande

- **Exiger une connexion** crée un seul utilisateur avec un nom d'utilisateur et un mot de passe. Dozzle écrit `/data/users.yml` et définit `authProvider: simple`. Consultez [Authentification simple](/fr/guide/authentication/simple) pour ajouter d'autres utilisateurs ou rôles plus tard. Pour utiliser un proxy comme Authelia ou Cloudflare Access, ou OpenID Connect, suivez plutôt le [guide d'authentification](/fr/guide/authentication).
- **Démarrer, arrêter et redémarrer les conteneurs** active les [actions sur les conteneurs](/fr/guide/actions) (`enableActions`).
- **Dozzle Cloud** relie cette instance à [Dozzle Cloud](/fr/guide/dozzle-cloud). **Connecter** enregistre d'abord vos choix, et l'assistant est de nouveau là à votre retour. Il ne s'affiche que si vous avez le droit de relier cette instance.

**Enregistrer et ouvrir mes logs** enregistre vos choix. S'ils nécessitent un redémarrage, Dozzle redémarre une seule fois, attend d'être de retour et vous connecte avec le compte que vous venez de créer. Si rien n'est choisi, l'assistant se ferme simplement. Fermer l'assistant n'enregistre rien, et il ne s'ouvre plus tout seul.

Si un réglage est déjà fixé par un flag ou une variable d'environnement, il est en lecture seule et l'indique.

Si Dozzle ne peut pas redémarrer tout seul (par exemple s'il ne trouve pas son propre conteneur), l'assistant affiche à la place les variables d'environnement à ajouter à votre fichier compose. Les paramètres affichent la même chose sur chaque page tant que des modifications attendent : un bandeau qui les compte, avec **Redémarrer Dozzle** ou ces lignes.

### Garder `/data` sur un volume

Les paramètres et les utilisateurs sont écrits dans `/data`, et sans volume ils disparaîtraient à la prochaine recréation du conteneur. Tant que `/data` n'est pas sur un volume, l'assistant est en lecture seule et montre comment le monter.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_data:/data
    ports:
      - 8080:8080
volumes:
  dozzle_data:
```

### Tout le reste

Ces réglages se trouvent dans les paramètres :

- **Paramètres → Sécurité** contient l'[accès shell](/fr/guide/shell), ainsi que les choix de connexion par proxy et OpenID Connect.
- **Paramètres → Hôtes** ajoute d'autres machines grâce aux [agents](/fr/guide/agent).
- **Paramètres → Mises à jour** garde Dozzle et vos conteneurs [à jour selon un planning](/fr/guide/updates#auto-updating-containers).

## <Icon icon="mdi:file-cog-outline" inline /> Où les paramètres sont enregistrés {#dozzle-yml}

L'assistant enregistre vos choix dans `/data/dozzle.yml`. Dozzle lit ce fichier une seule fois au démarrage, c'est pourquoi les modifications nécessitent un redémarrage. Dozzle redémarre tout seul depuis l'assistant, vous n'avez donc pas à le faire à la main. Les clés de mise à jour automatique font exception : Dozzle les relit chaque minute, elles s'appliquent donc sans redémarrage. `remoteAgents` est l'autre exception : les hôtes sont connectés dès qu'ils sont ajoutés.

```yaml [/data/dozzle.yml]
authProvider: simple
enableActions: true
enableShell: false
autoUpdate: weekly
autoUpdateTime: "03:00"
updateContainers: labelled
remoteAgents:
  - 10.0.0.5:7007|nas
privateAgents:
  - 10.0.0.5:7007|nas
```

| Clé                | Valeurs                                                                                                           | Équivalent à               |
| ------------------ | ----------------------------------------------------------------------------------------------------------------- | -------------------------- |
| `authProvider`     | `none`, `simple`, `forward-proxy`                                                                                 | `DOZZLE_AUTH_PROVIDER`     |
| `enableActions`    | `true`, `false`                                                                                                   | `DOZZLE_ENABLE_ACTIONS`    |
| `enableShell`      | `true`, `false`                                                                                                   | `DOZZLE_ENABLE_SHELL`      |
| `autoUpdate`       | `off`, `daily`, `weekly`                                                                                          | `DOZZLE_AUTO_UPDATE`       |
| `autoUpdateTime`   | `HH:MM`, heure locale du serveur                                                                                  | `DOZZLE_AUTO_UPDATE_TIME`  |
| `updateContainers` | `off` (Dozzle seulement), `labelled`, `all`. Les conteneurs que le planning met à jour. Absent vaut `labelled`    | `DOZZLE_UPDATE_CONTAINERS` |
| `autoUpdateDelay`  | `0` à `30`, en jours. Le temps qu'une image plus récente attend avant que le planning l'installe. Absent vaut `0` | `DOZZLE_AUTO_UPDATE_DELAY` |
| `remoteAgents`     | liste d'adresses d'agents                                                                                         | `DOZZLE_REMOTE_AGENT`      |
| `privateAgents`    | agents de `remoteAgents` qui utilisent le [certificat privé](/fr/guide/agent#private-certificate)                 | aucune                     |

Les flags et les variables d'environnement l'emportent toujours sur le fichier. Si `DOZZLE_ENABLE_ACTIONS` est défini, la valeur de `dozzle.yml` est ignorée et l'assistant affiche l'interrupteur comme verrouillé. Pour gérer à nouveau un réglage depuis l'assistant, retirez la variable de votre fichier compose. `remoteAgents` fonctionne autrement : les agents du fichier s'ajoutent à ceux de `DOZZLE_REMOTE_AGENT` au lieu d'être remplacés par eux.

## <Icon icon="mdi:update" inline /> Comment Dozzle se met à jour lui-même {#self-update}

Dozzle se met à jour lui-même via l'action `Update` sur son propre conteneur ou selon la planification de mise à jour automatique. Les deux font la même chose :

1. Dozzle récupère le tag d'image qu'il exécute. Si le tag pointe toujours vers l'image en cours, il s'arrête là et indique qu'il est à jour.
2. Dozzle lance, à partir de la nouvelle image, un conteneur auxiliaire éphémère qui a accès au même socket Docker. Dozzle disparaît quelques secondes plus tard.
3. Le conteneur auxiliaire renomme l'ancien conteneur et crée un remplaçant sous le nom d'origine avec la même configuration, les mêmes réseaux et les mêmes volumes. Ce n'est qu'ensuite qu'il arrête l'ancien conteneur et démarre le remplaçant. Les volumes anonymes sont conservés aussi, donc les données de `/data` survivent même sans volume nommé.
4. Le conteneur auxiliaire attend que le remplaçant reste en marche (et en bonne santé, s'il a un healthcheck). Si c'est le cas, l'ancien conteneur est supprimé sans toucher à ses volumes, et l'image d'avant la précédente est [nettoyée](/fr/guide/updates#cleaning-up-old-images) comme après toute autre mise à jour. Sinon, le remplaçant est supprimé, l'ancien conteneur reprend son nom et redémarre.

Les conteneurs lancés avec `--rm` se mettent à jour de la même façon. L'ancien conteneur se supprime en s'arrêtant, mais le remplaçant détient déjà ses volumes à ce moment-là, donc ils sont conservés. Si la mise à jour doit revenir en arrière, le conteneur auxiliaire recrée l'ancien conteneur à partir de sa configuration enregistrée.

Les logs du conteneur auxiliaire sont la seule trace d'une mise à jour. Il se supprime à la fin, donc pour en suivre une, surveillez le conteneur `dozzle-self-update-*` pendant qu'il tourne.

Certaines installations ne peuvent pas se mettre à jour ainsi :

- **Les actions doivent être activées.** Pour se mettre à jour lui-même, Dozzle a besoin de `DOZZLE_ENABLE_ACTIONS`, et l'action `Update` nécessite le rôle actions quand la connexion est activée.
- **En mode serveur, y compris en service Swarm.** Quand Dozzle tourne comme tâche d'un service Swarm, il n'y a pas de conteneur auxiliaire : Dozzle demande au manager Swarm de faire passer le service sur la nouvelle image, et les réglages de mise à jour et de rollback de Swarm s'appliquent. Dozzle doit pour cela tourner sur un nœud manager. Avec plusieurs réplicas, seul le premier exécute la planification. Kubernetes et les agents Dozzle ne se mettent pas à jour eux-mêmes.
- **Les tags de version fixes ne se mettent jamais à jour.** Récupérer `amir20/dozzle:v8.12.0` renvoie toujours la même image, la mise à jour automatique n'est donc pas disponible et une mise à jour manuelle indique que tout est à jour. Utilisez `latest` ou changez le tag vous-même.

## <Icon icon="mdi:shield-lock-outline" inline /> Sécurité

- **La connexion est enregistrée en premier et appliquée par le même redémarrage.** Si un autre choix ne peut pas être enregistré, la connexion l'est quand même.
- **Seul un utilisateur connecté peut modifier les actions, le shell et la mise à jour automatique, ajouter ou retirer des hôtes, ou redémarrer Dozzle.** L'utilisateur doit avoir tous les rôles. Les paramètres suivent les mêmes règles et indiquent pourquoi une valeur est en lecture seule.
- **Sans connexion, seule une nouvelle installation a une fenêtre de 15 minutes.** Quand `authProvider` vaut `none`, ces réglages ne peuvent être modifiés que dans les 15 minutes qui suivent le premier démarrage d'une nouvelle installation, c'est-à-dire dont `/data` était vide. Une installation qui a déjà des données de démarrages précédents n'a jamais cette fenêtre, un redémarrage de l'hôte ou une mise à jour de l'image ne peut donc pas l'ouvrir. En dehors de la fenêtre, utilisez les variables d'environnement ou activez la connexion.
- **Les routes sont toujours décidées au démarrage.** L'assistant écrit uniquement dans `dozzle.yml`. Les endpoints des actions et du shell sont enregistrés au démarrage de Dozzle, exactement comme avec les variables d'environnement, donc rien n'est activé tant que Dozzle n'a pas redémarré.
