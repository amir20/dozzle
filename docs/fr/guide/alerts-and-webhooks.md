---
title: Alertes
description: Configurez des alertes Dozzle sur les logs des conteneurs Docker, les métriques CPU et mémoire et les évènements de cycle de vie, et envoyez-les vers un webhook, Slack, Discord ou ntfy.
sourceHash: d307bae77dca
---

# Alertes

Dozzle peut surveiller les logs des conteneurs, les métriques de ressources et les évènements de cycle de vie, et vous notifier dès qu'une condition que vous décrivez est remplie. Les règles s'écrivent sous forme d'expressions, sont évaluées sur votre propre instance et sont livrées à un webhook, à Slack, à Discord ou à ntfy.

Les règles vivent toujours ici, sur l'instance auto-hébergée, parce que c'est là que sont vos logs. Si vous avez relié l'instance à [Dozzle Cloud](/fr/guide/dozzle-cloud), ces mêmes règles l'alimentent, et la distribution (regroupement, résumés, mise en sourdine, canaux mobiles) se configure là-bas plutôt que destination par destination ci-dessous.

## <Icon icon="mdi:format-list-bulleted-type" inline /> Types d'alertes

Dozzle prend en charge trois types d'alertes, toutes configurées de la même façon depuis la page **Notifications** :

| Type                           | Se déclenche sur                                   | Exemple d'usage                 |
| ------------------------------ | -------------------------------------------------- | ------------------------------- |
| [**Log**](#log-alerts)         | Un message de log correspondant à un motif         | Erreurs 5xx, traces d'exécution |
| [**Métrique**](#metric-alerts) | Le CPU ou la mémoire franchissant un seuil         | Conteneur dépassant 90 % de CPU |
| [**Évènement**](#event-alerts) | Les évènements de cycle de vie remontés par Docker | Kills OOM, conteneurs non sains |

Chaque alerte associe une **expression de conteneur** (quels conteneurs surveiller) à une **expression de déclenchement** (la condition qui déclenche).

> [!IMPORTANT]
> Les configurations d'alertes et de destinations sont stockées dans le dossier `/data`. Vous devez monter ce dossier en volume pour conserver vos paramètres de notification entre les redémarrages du conteneur.

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -v /path/to/data:/data -p 8080:8080 amir20/dozzle:latest
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /path/to/data:/data
    ports:
      - 8080:8080
```

:::

## <Icon icon="mdi:send-outline" inline /> Configurer une destination

Avant de créer des alertes, vous devez configurer au moins une destination de notification. Allez sur la page **Notifications** de Dozzle et cliquez sur **Ajouter une destination**.

### Webhook

Les webhooks envoient une requête HTTP POST vers l'URL de votre choix. Dozzle inclut des modèles de payload intégrés pour les services les plus courants :

- **Slack**, mis en forme avec des blocs et du markdown
- **Discord**, mis en forme pour l'API webhook de Discord
- **ntfy**, mis en forme pour les notifications push de [ntfy.sh](https://ntfy.sh)
- **Custom**, un payload JSON générique que vous pouvez adapter

Vous pouvez aussi écrire votre propre modèle de payload avec la syntaxe `text/template` de Go. Les variables suivantes sont disponibles :

<div v-pre>

| Variable                  | Description                                             | Alertes   |
| ------------------------- | ------------------------------------------------------- | --------- |
| `{{.Detail}}`             | Résumé (message de log ou valeurs de métriques)         | toutes    |
| `{{.Container.Name}}`     | Nom du conteneur                                        | toutes    |
| `{{.Container.Image}}`    | Image du conteneur                                      | toutes    |
| `{{.Container.HostName}}` | Nom de l'hôte Docker                                    | toutes    |
| `{{.Container.State}}`    | État du conteneur                                       | toutes    |
| `{{.Container.Labels}}`   | Labels du conteneur (map)                               | toutes    |
| `{{.Log.Message}}`        | Contenu du message de log                               | log       |
| `{{.Log.Level}}`          | Niveau de log                                           | log       |
| `{{.Log.Timestamp}}`      | Horodatage du log                                       | log       |
| `{{.Log.Stream}}`         | Type de flux (stdout/stderr)                            | log       |
| `{{.Stat.CPUPercent}}`    | Pourcentage d'utilisation CPU                           | métrique  |
| `{{.Stat.MemoryPercent}}` | Pourcentage d'utilisation mémoire                       | métrique  |
| `{{.Stat.MemoryUsage}}`   | Utilisation mémoire en octets                           | métrique  |
| `{{.Event.Name}}`         | Nom de l'évènement (alertes d'évènements)               | évènement |
| `{{.Event.Attributes}}`   | Map des attributs de l'évènement (alertes d'évènements) | évènement |
| `{{.Subscription.Name}}`  | Nom de la règle d'alerte                                | toutes    |
| `{{.Timestamp}}`          | Heure de création de la notification                    | toutes    |

`.Log`, `.Stat` et `.Event` ne sont renseignés que pour leur propre type d'alerte. Une destination reçoit tous les types, donc un modèle qui lit `{{.Log.Level}}` échoue à l'envoi pour les alertes de métriques et d'évènements, y compris les avis de mise à jour. Protégez ces champs avec `{{ with .Log }}{{ .Level }}{{ end }}`, ou utilisez `{{.Detail}}`, que toutes les alertes renseignent. Le bouton **Tester** vous prévient quand le modèle échoue pour un type d'alerte qu'il n'a pas envoyé.

`{{.Timestamp}}` s'affiche au format horaire par défaut de Go, que des services comme Discord rejettent. Formatez-le plutôt en ISO 8601 :

```json
{
  "embeds": [{ "timestamp": "{{ .Timestamp.UTC.Format `2006-01-02T15:04:05Z07:00` }}" }]
}
```

`.Container.Labels` est une map. Lisez un label précis avec `index`, par exemple le projet Compose ou le projet Coolify auquel appartient un conteneur :

```
{{ index .Container.Labels `com.docker.compose.project` }}
{{ index .Container.Labels `coolify.projectName` }}
```

</div>

> [!TIP]
> Utilisez le bouton **Test** pour vérifier que votre webhook fonctionne avant d'enregistrer.

#### Garder l'URL hors du fichier

Les URL de webhook pour Slack, Discord et les services similaires contiennent le jeton. Pour garder `notifications.yml` sous contrôle de version, placez l'URL dans une variable d'environnement et référencez-la avec `${VAR}` dans l'URL ou dans n'importe quelle valeur d'en-tête. Cela fonctionne aussi en la saisissant dans le formulaire.

```yaml
dispatchers:
  - id: 1
    name: Slack
    type: webhook
    url: ${SLACK_WEBHOOK_URL}
    headers:
      Authorization: Bearer ${NTFY_TOKEN}
```

Dozzle enregistre et affiche le marqueur tel quel. La valeur est lue au moment de l'envoi d'une notification, dans l'environnement du Dozzle qui l'envoie. Avec des [agents](/fr/guide/agent), les alertes sur les conteneurs d'un agent sont envoyées par cet agent, donc définissez aussi la variable sur chaque agent. Si elle y manque, l'envoi échoue avec `environment variable ... is not set`.

Seule la forme `${VAR}` est remplacée ; un simple `$VAR` est laissé tel quel. Les variables qui commencent par `DOZZLE_`, `AWS_`, `GOOGLE_`, `AZURE_`, `KUBERNETES_` ou `DOCKER_` sont refusées, car toute personne pouvant modifier un webhook décide où il envoie. Toute autre variable de l'environnement de Dozzle peut être lue de cette façon, n'y gardez donc pas de secrets sans rapport.

### Dozzle Cloud <CloudBadge />

Les instances reliées obtiennent **Dozzle Cloud** comme destination automatiquement. Contrairement à un webhook brut, il regroupe les pannes répétées en une seule notification, résume ce qui s'est passé et diffuse vers e-mail, Telegram, Discord, Slack, ntfy et les notifications navigateur sans avoir à configurer chacun ici. Voir [Dozzle Cloud](/fr/guide/dozzle-cloud).

## <Icon icon="mdi:plus-circle-outline" inline /> Créer une alerte

Allez sur la page **Notifications** et cliquez sur **Ajouter une alerte**. Chaque alerte a une **expression de conteneur** plus une expression de déclenchement de type **log**, **métrique** ou **évènement**.

### Alerte pour une application {#alert-for-one-app}

Le plus rapide est de partir de la page de l'application : ouvrez le menu **⋮** et choisissez **M'alerter à propos de** suivi du nom de l'application. Choisissez quand être prévenu : **En cas de plantage**, **En cas de mauvaise santé** ou **En cas d'erreur dans les logs**, puis où envoyer l'alerte.

L'alerte couvre toutes les copies de l'application et reste active après une mise à jour. Elle est enregistrée sous forme de règles ordinaires sur la page **Notifications**, où vous pouvez les modifier. Sur Kubernetes, **En cas de mauvaise santé** n'est pas proposé.

### Expression de conteneur

L'expression de conteneur sélectionne les conteneurs à surveiller. Propriétés disponibles :

| Propriété  | Type   | Exemple                         |
| ---------- | ------ | ------------------------------- |
| `name`     | chaîne | `name contains "api"`           |
| `image`    | chaîne | `image == "nginx:latest"`       |
| `state`    | chaîne | `state == "running"`            |
| `health`   | chaîne | `health == "unhealthy"`         |
| `hostName` | chaîne | `hostName == "prod-host"`       |
| `labels`   | map    | `labels["env"] == "production"` |

Vous pouvez combiner les conditions avec `&&` (ET), `||` (OU) et `!` (NON) :

```
name contains "api" && labels["env"] == "production"
```

## <Icon icon="mdi:text-search" inline /> Alertes de log

### Expression de log

L'expression de log filtre les messages de log qui déclenchent l'alerte. Propriétés disponibles :

| Propriété | Type       | Exemple                    |
| --------- | ---------- | -------------------------- |
| `message` | chaîne/map | `message contains "error"` |
| `level`   | chaîne     | `level == "error"`         |
| `stream`  | chaîne     | `stream == "stderr"`       |
| `type`    | chaîne     | `type == "complex"`        |

Pour les logs JSON, vous pouvez accéder aux champs imbriqués avec la notation par points :

```
message.status >= 500 && message.path contains "/api"
```

Les opérateurs de chaîne pris en charge incluent `contains`, `startsWith`, `endsWith` et `matches` (regex).

### Délai entre les alertes

Ce délai limite chaque règle de logs à une alerte par conteneur pendant la durée choisie. Les correspondances suivantes sont ignorées, même si le message ou sa gravité change. Les autres conteneurs et règles ne sont pas affectés.

Il est désactivé par défaut, ou fixé à 10 secondes pour les règles Dozzle Cloud avec **Envoyer immédiatement**. Laissez-le désactivé si votre destination a besoin de chaque correspondance.

### Exemples de logs

**Alerter sur toutes les erreurs des conteneurs de production :**

```
Container: labels["env"] == "production"
Log:       level == "error"
```

**Alerter sur les erreurs HTTP 5xx des conteneurs API :**

```
Container: name contains "api"
Log:       message.status >= 500
```

**Alerter sur toute sortie stderr d'une image précise :**

```
Container: image startsWith "myapp/"
Log:       stream == "stderr"
```

**Alerter sur les réponses lentes de l'API en production :**

```
Container: name contains "api" && labels["env"] == "production"
Log:       message.duration > 5000 && message.path contains "/api"
```

**Alerter sur les échecs d'authentification avec une regex :**

```
Container: name contains "auth" || name contains "gateway"
Log:       message matches "(?i)(unauthorized|forbidden|invalid token)"
```

> [!NOTE]
> L'éditeur d'alertes propose l'autocomplétion et une validation en temps réel. Vous pouvez prévisualiser les conteneurs et les logs correspondants avant d'enregistrer.

## <Icon icon="mdi:chart-line" inline /> Alertes de métriques

Les alertes de métriques se déclenchent quand l'utilisation CPU, mémoire ou disque d'un conteneur franchit un seuil. L'expression de déclenchement est évaluée sur une moyenne lissée des statistiques échantillonnées sur une fenêtre glissante, ce qui évite les fausses alertes dues à de courts pics.

### Expression de métrique

Propriétés disponibles :

| Propriété     | Type   | Description                                                    |
| ------------- | ------ | -------------------------------------------------------------- |
| `cpu`         | nombre | Pourcentage d'utilisation CPU (0–100), identique à l'interface |
| `memory`      | nombre | Pourcentage d'utilisation mémoire (0–100)                      |
| `memoryUsage` | nombre | Utilisation mémoire en octets                                  |
| `mounts`      | liste  | Espace libre sur les montages du conteneur (ci-dessous)        |

Chaque entrée de `mounts` contient :

| Propriété        | Type   | Description                                               |
| ---------------- | ------ | --------------------------------------------------------- |
| `destination`    | chaîne | Où le montage apparaît dans le conteneur, par ex. `/data` |
| `totalBytes`     | nombre | Taille du système de fichiers en octets                   |
| `freeBytes`      | nombre | Espace libre en octets                                    |
| `availableBytes` | nombre | Identique à `freeBytes`                                   |
| `usedBytes`      | nombre | Espace utilisé en octets                                  |
| `usedPercent`    | nombre | Espace utilisé en pourcentage (0–100)                     |

Utilisez `any(mounts, ...)` pour déclencher dès qu'au moins un montage remplit la condition. Les montages dont l'espace libre ne peut pas être mesuré (par exemple les volumes Windows, ou une erreur de permission) sont ignorés : ils ne déclenchent jamais d'alerte.

### Temporisation et fenêtre d'échantillonnage

- **Fenêtre d'échantillonnage** : le nombre de secondes de statistiques moyennées avant l'évaluation de l'expression. Les fenêtres longues lissent les pics, les courtes réagissent plus vite.
- **Temporisation** : le nombre minimum de secondes entre deux déclenchements consécutifs pour le même conteneur. Évite les avalanches d'alertes quand un conteneur reste au-dessus du seuil.

### Exemples de métriques

**CPU élevé sur les conteneurs de production :**

```
Container: labels["env"] == "production"
Metric:    cpu > 90
```

**Pression mémoire sur un service précis :**

```
Container: name contains "api"
Metric:    memory > 85
```

**Utilisation mémoire absolue (1 Gio) :**

```
Container: name == "postgres"
Metric:    memoryUsage > 1073741824
```

**Un montage presque plein (un montage au-delà de 85 %) :**

```
Container: name == "nextcloud"
Metric:    any(mounts, .usedPercent >= 85)
```

**Moins de 20 Gio libres sur un montage :**

```
Container: name == "postgres"
Metric:    any(mounts, .destination == "/var/lib/postgresql/data" && .availableBytes < 21474836480)
```

## <Icon icon="mdi:bell-outline" inline /> Alertes d'évènements

Les alertes d'évènements se déclenchent sur les évènements de cycle de vie des conteneurs Docker, ce qui est pratique pour repérer les plantages, les kills OOM et les changements d'état de santé sans analyser les logs.

### Expression d'évènement

Propriétés disponibles :

| Propriété    | Type       | Description                                                   |
| ------------ | ---------- | ------------------------------------------------------------- |
| `name`       | chaîne     | Nom de l'évènement (voir plus bas)                            |
| `actorId`    | chaîne     | Identifiant de l'acteur Docker (en général l'id du conteneur) |
| `attributes` | map        | Attributs de l'évènement Docker (variables selon le type)     |
| `timestamp`  | date/heure | Moment où l'évènement s'est produit                           |

Les noms d'évènements Docker courants sont `start`, `stop`, `die`, `kill`, `oom`, `restart`, `destroy` et `health_status`. Mettre à jour ou recréer un conteneur supprime l'ancien : `destroy` se déclenche donc aussi dans ce cas, souvent sous un nom temporaire comme `web-dozzle-old-<id>`.

Pour les évènements `health_status`, Dozzle expose l'état courant dans `attributes["healthStatus"]` (`healthy` ou `unhealthy`).

### Mise à jour disponible

Dozzle émet aussi un évènement `update_available` quand une image plus récente est publiée pour un conteneur. Une fois par jour, à une heure aléatoire, il vérifie chaque conteneur qui ne porte pas le label `dev.dozzle.update: off`, et alerte une seule fois par nouvelle image. Pour vérifier plus ou moins souvent, définissez `DOZZLE_IMAGE_CHECK_INTERVAL` sur une durée telle que `6h`, avec un minimum de `1h`. Un redémarrage de Dozzle peut répéter une alerte pour une mise à jour déjà signalée. La vérification ne tourne que si au moins une alerte d'évènement est activée, et jamais quand `--image-check-mode` vaut `manual` ou `off`.

| Attribut         | Description                                    |
| ---------------- | ---------------------------------------------- |
| `image`          | Référence de l'image exécutée par le conteneur |
| `currentVersion` | Version de l'image en cours d'exécution        |
| `latestVersion`  | Version de l'image plus récente                |
| `currentDigest`  | Digest de l'image en cours d'exécution         |
| `latestDigest`   | Digest de l'image plus récente                 |

Les versions proviennent du label `org.opencontainers.image.version` de l'image. Beaucoup d'images ne le définissent pas, donc l'une ou l'autre version peut être vide. Dozzle ne lit pas non plus la nouvelle version quand votre quota de pulls Docker Hub est presque épuisé.

### Exemples d'évènements

**Alerter quand un conteneur de production s'arrête :**

```
Container: labels["env"] == "production"
Event:     name == "die"
```

**Alerter sur les kills OOM :**

```
Container: true
Event:     name == "oom"
```

**Alerter quand un conteneur devient non sain :**

```
Container: true
Event:     name == "health_status" && attributes["healthStatus"] == "unhealthy"
```

**Alerter quand une image plus récente est disponible :**

```
Container: true
Event:     name == "update_available"
```

Dans un modèle de webhook, les versions se trouvent sous `.Event.Attributes` :

<div v-pre>

```
New version for {{ .Container.Name }}: {{ .Event.Attributes.currentVersion }} -> {{ .Event.Attributes.latestVersion }}
```

</div>

**Alerter sur les sorties inattendues (en ignorant les arrêts propres) :**

Les codes de sortie 0 (succès), 130 (SIGINT), 143 (SIGTERM) et 137 (SIGKILL) surviennent lors d'un `docker stop`, d'un Ctrl+C ou d'un cycle de mise à jour, ils sont donc exclus pour éviter le bruit. Les vraies sorties en erreur (1, 2, 125, ...) déclenchent toujours l'alerte.

```
Container: name contains "worker"
Event:     name == "die" && !(attributes["exitCode"] in ["0", "130", "143", "137"])
```

## <Icon icon="mdi:cog-outline" inline /> Gérer les alertes

Depuis la page Notifications, vous pouvez :

- **Activer ou désactiver** des alertes sans les supprimer
- **Modifier** les expressions et les destinations d'une alerte
- **Consulter les statistiques**, dont le nombre de déclenchements, les conteneurs correspondants et la date du dernier déclenchement
- **Supprimer** les alertes devenues inutiles
