---
title: Mode agent
description: Utilisez Dozzle en mode agent pour consulter les logs d'hôtes Docker distants via TLS, organiser les hôtes en groupes et verrouiller les agents avec votre propre certificat.
sourceHash: d29a734c15b5
---

# Mode agent

<Badge type="warning" text="Docker uniquement" />

Dozzle peut fonctionner en mode agent, ce qui permet d'exposer des hôtes Docker à d'autres instances de Dozzle. Toute la communication passe par une connexion sécurisée en TLS. Vous pouvez donc déployer Dozzle sur un hôte distant et vous y connecter depuis votre machine locale.

> [!WARNING] Un agent n'est privé que dans la mesure où son réseau l'est
> Le certificat livré avec Dozzle est le même dans toutes les copies de l'image. Il chiffre la connexion mais ne prouve pas qui se trouve à l'autre bout. Quiconque peut joindre le port `7007` peut brancher son propre Dozzle sur votre agent, lire tous les logs de cet hôte et exécuter des commandes dans ses conteneurs. Désactiver les actions ou le shell sur votre propre hub ne l'empêche pas d'exécuter des commandes ou des actions. Seul `DOZZLE_ENABLE_ACTIONS` ou `DOZZLE_ENABLE_SHELL` à `false` sur l'agent lui-même le fait, et les logs restent lisibles dans tous les cas, voir [désactiver les actions et le shell](#disabling-actions-and-shell).
>
> Gardez le port `7007` sur un réseau privé, et si l'agent est joignable depuis ailleurs, [générez votre propre certificat](#certificats-personnalises) pour que les agents n'acceptent que votre hub.

> [!NOTE] Vous utilisez Docker Swarm ?
> Si vous utilisez le mode Docker Swarm, vous n'avez pas besoin d'agents. Dozzle se découvre automatiquement et crée un cluster en mode swarm. Voir [Mode Swarm](/fr/guide/swarm-mode) pour plus d'informations.

## <Icon icon="mdi:plus-box-outline" inline /> Comment créer un agent

Pour créer un agent Dozzle, lancez Dozzle avec la sous-commande `agent`. Voici un exemple :

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -v dozzle_agent_data:/data -p 7007:7007 amir20/dozzle:latest agent
```

```yaml [docker-compose.yml]
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_agent_data:/data
    ports:
      - 7007:7007

volumes:
  dozzle_agent_data:
```

:::

> [!NOTE] Utilisateurs d'un proxy de socket Docker
> Si vous utilisez un agent distant, vous **NE POUVEZ PAS** ajouter un proxy de socket par-dessus l'agent. Les agents Dozzle **REMPLACENT** l'usage d'un proxy, voir [Hôtes distants](/fr/guide/remote-hosts) pour plus d'informations et pour savoir comment utiliser un proxy de socket à la place d'un agent.

L'agent démarre et écoute sur le port `7007`. Vous pouvez vous y connecter depuis l'interface de Dozzle en fournissant l'adresse IP et le port de l'agent. L'agent n'affiche que les conteneurs disponibles sur l'hôte où il tourne.

> [!TIP]
> Vous n'avez pas besoin d'exposer le port 7007 si vous utilisez un réseau Docker. L'agent est joignable par les autres conteneurs du même réseau. C'est la façon la plus sûre de faire tourner un agent, puisque rien en dehors de ce réseau ne peut l'atteindre.

## <Icon icon="mdi:connection" inline /> Comment se connecter à un agent

Pour vous connecter à un agent, fournissez son adresse IP et son port. Voici un exemple :

::: code-group

```sh
docker run -p 8080:8080 amir20/dozzle:latest --remote-agent agent:7007
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_REMOTE_AGENT=agent:7007
    ports:
      - 8080:8080 # Port de l'interface Dozzle
```

:::

Notez qu'il n'est pas nécessaire de monter le socket Docker local pour se connecter à des agents, auquel cas l'interface n'affiche que les conteneurs disponibles sur les agents.

> [!TIP]
> Si vous voulez aussi inclure les conteneurs de l'hôte dans l'interface, montez le socket `docker.sock` comme dans l'exemple de [prise en main](/fr/guide/getting-started).

> [!TIP]
> Vous pouvez vous connecter à plusieurs agents en fournissant plusieurs variables d'environnement `DOZZLE_REMOTE_AGENT`. Par exemple, `DOZZLE_REMOTE_AGENT=agent1:7007,agent2:7007`.

> [!TIP]
> En mode serveur, vous pouvez aussi ajouter un agent depuis l'interface, avec **Ajouter l'hôte** en bas de la liste des hôtes, dans **Paramètres → Hôtes** ou à l'étape Hôtes de l'[assistant de configuration](/fr/guide/setup-wizard). Dozzle se connecte à l'agent avant de l'enregistrer, et l'hôte apparaît sans redémarrage. Les agents ajoutés ainsi sont enregistrés dans `/data/dozzle.yml`, donc `/data` doit être sur un volume. Les agents définis par `DOZZLE_REMOTE_AGENT` restent tels quels et ne peuvent pas être retirés depuis l'interface.

## <Icon icon="mdi:group" inline /> Groupes d'hôtes

Quand vous gérez de nombreux agents répartis sur différents environnements, vous pouvez affecter chaque agent à un groupe nommé. Les groupes apparaissent sous forme de sections repliables dans la barre latérale, et chaque groupe dispose d'un bouton « tout fusionner » pour voir les logs combinés de tous les hôtes du groupe.

Le format de la chaîne de connexion est `endpoint|name|group`, les trois parties sont optionnelles :

| Format                          | Résultat                               |
| ------------------------------- | -------------------------------------- |
| `agent:7007`                    | Pas de nom personnalisé, pas de groupe |
| `agent:7007\|web-1`             | Nom personnalisé, pas de groupe        |
| `agent:7007\|web-1\|Production` | Nom personnalisé + groupe              |
| `agent:7007\|\|Production`      | Nom d'hôte par défaut + groupe         |

::: code-group

```sh
docker run -p 8080:8080 amir20/dozzle:latest \
  --remote-agent "agent1:7007|web-1|Production" \
  --remote-agent "agent2:7007|web-2|Production" \
  --remote-agent "agent3:7007|dev-1|Development"
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      - DOZZLE_REMOTE_AGENT=agent1:7007|web-1|Production,agent2:7007|web-2|Production,agent3:7007|dev-1|Development
    ports:
      - 8080:8080
```

:::

La barre latérale affichera :

```
▾ Production
    web-1
    web-2
▾ Development
    dev-1
  ungrouped-host   ← les agents sans groupe apparaissent en dessous
```

Cliquer sur l'icône de fusion à côté d'un nom de groupe ouvre une vue de logs combinée qui streame depuis tous les hôtes du groupe. Cette vue fusionnée est aussi accessible directement à l'adresse `/host-group/<group-name>`.

Les agents sans groupe continuent de fonctionner exactement comme avant et apparaissent sous les sections groupées.

> [!TIP]
> Les alertes sur les conteneurs d'un agent sont vérifiées et envoyées par l'agent lui-même. Dozzle envoie ses règles d'alerte à l'agent à chaque connexion, et l'agent en garde une copie dans `/data`. Placez `/data` sur un volume si l'agent doit continuer à alerter après un redémarrage pendant que Dozzle est arrêté, par exemple quand les deux sont mis à jour en même temps.

## <Icon icon="mdi:alert-circle-outline" inline /> Problèmes courants

### Un agent n'apparaît pas

Si vous voyez `An agent with an existing ID was found. Removing the duplicate host.`, c'est que deux hôtes utilisent le même identifiant de serveur.

Dozzle utilise l'API Docker pour collecter des informations sur les hôtes. Chaque agent a besoin d'un identifiant d'hôte unique qui reste le même entre les redémarrages, afin d'être identifié correctement. Actuellement, les agents identifient l'hôte par l'identifiant système de Docker ou par l'identifiant de nœud.

Dans un environnement Swarm, c'est l'identifiant de nœud qui est utilisé. Si vous constatez que tous les hôtes ne sont pas visibles, cela peut venir d'hôtes en double configurés avec le même identifiant d'hôte.

Pour résoudre ce problème, supprimez `/var/lib/docker/engine-id` de votre système et redémarrez. Cela élimine les conflits causés par des identifiants d'hôte en double. Pour plus d'informations et de conseils de dépannage, consultez la [FAQ](/fr/guide/faq#i-am-seeing-duplicate-hosts-error-in-the-logs-how-do-i-fix-it).

## <Icon icon="mdi:cog-outline" inline /> Options avancées

### Configurer un healthcheck

Vous pouvez définir un healthcheck pour l'agent, comme pour l'instance Dozzle principale. En mode agent, le healthcheck vérifie la connexion de l'agent à Docker. Si Docker n'est pas joignable, l'agent est marqué comme non sain et n'apparaît pas dans l'interface.

Pour mettre en place le healthcheck, utilisez la sous-commande `healthcheck`. Voici un exemple :

```yml
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    healthcheck:
      test: ["CMD", "/dozzle", "healthcheck"]
      interval: 5s
      retries: 5
      start_period: 5s
      start_interval: 5s
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 7007:7007
```

### Changer le nom de l'agent

Comme pour une instance Dozzle, vous pouvez changer le nom de l'agent avec la variable d'environnement `DOZZLE_HOSTNAME`. Voici un exemple :

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -p 7007:7007 amir20/dozzle:latest agent --hostname my-special-name
```

```yaml [docker-compose.yml]
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_HOSTNAME=my-special-name
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 7007:7007
```

:::

Le nom de l'agent devient `my-special-name` et sera repris dans l'interface lors de la connexion à l'agent.

### Configurer des filtres

Vous pouvez configurer des filtres sur l'agent pour limiter les conteneurs auxquels il a accès. Ces filtres sont transmis directement à Docker et restreignent ce que Dozzle peut voir.

```yaml
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_FILTER=label=color
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
```

L'agent n'affichera que les conteneurs portant le label `color`. Gardez à l'esprit que ces filtres se combinent avec les filtres de l'interface pour restreindre encore la liste des conteneurs. Pour en savoir plus sur les différents types de filtres, lisez la [documentation des filtres](/fr/guide/filters#ui-agents-and-user-filters).

### Désactiver les actions et le shell {#disabling-actions-and-shell}

Les actions et le shell ne fonctionnent sur un agent que si le hub et l'agent les autorisent tous les deux. Le hub les active avec `DOZZLE_ENABLE_ACTIONS` et `DOZZLE_ENABLE_SHELL`. Un agent lit les deux mêmes variables : non définies, il suit ce que le hub autorise, et à `false`, il refuse. C'est utile quand le hub autorise les actions sur la plupart des hôtes, mais qu'un hôte doit rester en lecture seule.

Les agents autorisent tout par défaut, et c'est voulu. Les utilisateurs, les [rôles](/fr/guide/authentication/simple) et les filtres sont tous sur le hub, donc le hub est le seul endroit qui décide qui peut faire quoi, et un agent exécute simplement ce que son hub demande. Mettre ces variables à `false` sur un agent ajoute une limite pour un hôte, ce n'est pas un second endroit où gérer les permissions.

```yaml
services:
  dozzle-agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_ENABLE_ACTIONS=false
      - DOZZLE_ENABLE_SHELL=false
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
```

`DOZZLE_ENABLE_ACTIONS=false` refuse le démarrage, l'arrêt, le redémarrage, la suppression, la mise à jour, le retour arrière et le nettoyage. `DOZZLE_ENABLE_SHELL=false` refuse l'attach et le shell. L'agent vérifie cela lui-même, donc une erreur sur le hub ne peut pas les contourner. Les mettre à `true` sur un agent ne fait rien à lui seul, car le hub doit toujours les activer.

L'agent communique ces réglages au hub lors de la connexion, et le hub masque les boutons pour cet hôte. Les mises à jour disponibles restent affichées mais ne peuvent pas être appliquées, et les mises à jour et nettoyages planifiés ignorent cet hôte.

### Certificats personnalisés

Dozzle est livré avec un certificat auto-signé que les deux extrémités se présentent mutuellement, et chaque extrémité ne fait confiance qu'à ce seul certificat. Il est compilé dans le binaire, donc identique dans toutes les installations de Dozzle, et n'importe qui peut l'extraire de l'image publique.

Il apporte donc du chiffrement, mais aucune authentification. Un agent ne peut pas distinguer votre hub de celui de quelqu'un d'autre. Sur un agent lancé avec les réglages par défaut, la seule chose qui tient les inconnus à distance est qu'ils ne peuvent pas joindre le port `7007`.

> [!WARNING] Quand vous avez besoin de votre propre certificat
> Si le port `7007` est joignable par quoi que ce soit que vous ne contrôlez pas, y compris parce qu'il est publié sur un hôte avec une IP publique, générez votre propre paire. Chaque déploiement qui le fait obtient un secret que personne d'autre ne détient.

Lancez `generate-certs` pour écrire une paire unique :

```sh
docker run --rm -v "$PWD":/out amir20/dozzle:latest generate-certs --cert-out /out/dozzle_cert.pem --key-out /out/dozzle_key.pem
```

Copiez les deux fichiers sur le hub et sur chaque agent. Dozzle les cherche dans `/dozzle_cert.pem` et `/dozzle_key.pem`, il suffit donc de les monter là. Vous pouvez les placer ailleurs avec les flags `--cert` et `--key` ou les variables d'environnement `DOZZLE_CERT` et `DOZZLE_KEY`.

Traitez la clé comme un mot de passe. Quiconque la détient peut se connecter à vos agents, et un agent rejette tout hub qui présente autre chose. Le hub et ses agents doivent donc recevoir la même paire et être redémarrés ensemble.

Voici un exemple utilisant les chemins par défaut :

```yml
services:
  agent:
    image: amir20/dozzle:latest
    command: agent
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    secrets:
      - source: cert
        target: /dozzle_cert.pem
      - source: key
        target: /dozzle_key.pem
    ports:
      - 7007:7007
secrets:
  cert:
    file: ./cert.pem
  key:
    file: ./key.pem
```

Ou avec des chemins personnalisés via des variables d'environnement :

```yml
services:
  agent:
    image: amir20/dozzle:latest
    command: agent
    environment:
      - DOZZLE_CERT=/certs/my-cert.pem
      - DOZZLE_KEY=/certs/my-key.pem
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./certs:/certs
    ports:
      - 7007:7007
```

Ou avec des flags en ligne de commande :

::: code-group

```sh
docker run -v /var/run/docker.sock:/var/run/docker.sock -v ./certs:/certs -p 7007:7007 amir20/dozzle:latest agent --cert /certs/my-cert.pem --key /certs/my-key.pem
```

```yaml [docker-compose.yml]
services:
  agent:
    image: amir20/dozzle:latest
    command: agent --cert /certs/my-cert.pem --key /certs/my-key.pem
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./certs:/certs
    ports:
      - 7007:7007
```

:::

> [!TIP]
> Les secrets Docker sont préférables pour fournir les certificats. Ils se créent avec la commande `docker secret create` ou, comme dans l'exemple ci-dessus, via `docker-compose.yml`. Les mêmes certificats doivent être fournis à l'instance Dozzle qui se connecte à l'agent.

Cela monte les fichiers de certificat et de clé dans l'agent. L'agent les utilise pour la communication. Les mêmes certificats doivent être fournis à l'instance Dozzle qui se connecte à l'agent.

Si vous préférez les générer avec openssl plutôt qu'avec `generate-certs` :

```sh
$ openssl genpkey -algorithm Ed25519 -out key.pem
$ openssl req -new -key key.pem -out request.csr -subj "/C=US/ST=California/L=San Francisco/O=My Company"
$ openssl x509 -req -in request.csr -signkey key.pem -out cert.pem -days 365
```

### Certificat privé pour les agents ajoutés depuis l'interface {#private-certificate}

Quand vous ajoutez un agent avec **Ajouter l'hôte**, la fenêtre propose une option **Certificat privé**. Elle est activée par défaut pour les nouveaux hôtes. Activée, seul ce Dozzle peut se connecter à l'agent, même si d'autres peuvent joindre le port `7007`.

À la première utilisation, Dozzle crée sa propre paire dans `/data/agent_cert.pem` et `/data/agent_key.pem`. Cette paire n'est jamais remplacée, les agents privés continuent donc de fonctionner après redémarrages et mises à jour. L'extrait compose de la fenêtre transmet la paire à l'agent via `DOZZLE_CERT_PEM` et `DOZZLE_KEY_PEM` :

```yaml [docker-compose.yml]
services:
  dozzle-agent:
    image: amir20/dozzle:vX.Y.Z # same tag as your Dozzle
    command: agent
    environment:
      DOZZLE_CERT_PEM: |
        -----BEGIN CERTIFICATE-----
        ...
        -----END CERTIFICATE-----
      DOZZLE_KEY_PEM: |
        -----BEGIN PRIVATE KEY-----
        ...
        -----END PRIVATE KEY-----
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 7007:7007
```

L'extrait contient la clé privée, traitez-le donc comme un mot de passe. L'option vaut pour un seul hôte : les agents existants, et ceux ajoutés avec l'option désactivée, gardent leur certificat. Dozzle enregistre les agents privés sous `privateAgents` dans `/data/dozzle.yml`. L'option n'est pas proposée quand Dozzle utilise déjà un [certificat personnalisé](#certificats-personnalises), car chaque agent a de toute façon besoin de cette paire. L'extrait utilise la même image que votre Dozzle. Un agent plus ancien ignore `DOZZLE_CERT_PEM` et `DOZZLE_KEY_PEM`, présente le certificat intégré et se fait refuser.

## <Icon icon="mdi:compare-horizontal" inline /> Comparaison entre agents et connexion distante

Les agents ressemblent aux connexions distantes, mais ils ont quelques avantages. En général, les agents sont préférables aux connexions distantes pour des raisons de performance et de sécurité. Voici une comparaison :

| Fonctionnalité | Agent                        | Connexion distante                   |
| -------------- | ---------------------------- | ------------------------------------ |
| Performance    | Meilleure, charge répartie   | Moins bonne côté interface           |
| Sécurité       | Chiffré, certificat au choix | Non sécurisée ou TLS Docker          |
| Simplicité     | Fonctionne d'emblée          | Nécessite d'exposer le socket Docker |
| Permissions    | Accès complet à Docker       | Contrôlables avec un proxy           |
| Healthcheck    | Healthcheck intégré          | Pas de healthcheck                   |
| Filtres        | Prend en charge les filtres  | Pas de prise en charge des filtres   |

Si vous prévoyez d'utiliser des connexions distantes, sécurisez la connexion avec TLS Docker ou un reverse proxy.
