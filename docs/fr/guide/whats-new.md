---
title: Ce qui arrive dans la v12
description: Dozzle v12 donne à chaque application une page et un log qui restent les mêmes après une mise à jour, et affiche d'abord les applications à surveiller.
sourceHash: 489f3df53736
---

# <Icon icon="mdi:party-popper" inline /> Ce qui arrive dans la v12

La v12 est construite autour de vos applications et non de leurs conteneurs. Une application est un service Compose, un service Swarm, un workload Kubernetes ou un conteneur lancé seul. Elle a une ligne, une page et un log, qui restent les mêmes quand une mise à jour ou un redéploiement remplace le conteneur.

## Une page et un log par application

- **La page continue après une mise à jour.** Quand un conteneur est remplacé, la page de l'application reste ouverte et les lignes du nouveau conteneur suivent celles de l'ancien. Une ligne dans le log marque l'endroit : la mise à jour avec ses versions, ou **Conteneur remplacé** avec la façon dont l'ancien s'est terminé.
- **Les copies ensemble.** Un service avec trois copies, c'est une ligne avec ×3 et un log avec les lignes des trois. Ouvrez le menu du nom pour masquer des copies, n'en afficher qu'une ou en redémarrer une.
- **Un lien qui dure.** L'adresse nomme l'application, par exemple `/app/<host>/<project>/<service>`, et non un ID de conteneur. Elle fonctionne encore après le prochain redéploiement.

Docker supprime le log d'un conteneur en même temps que le conteneur. Pour remonter dans des conteneurs déjà supprimés, il faut [Dozzle Cloud](/fr/guide/dozzle-cloud), qui conserve leurs lignes.

## Trouver le bon moment

- **Volume de logs.** Une bande au-dessus du log montre combien a été enregistré et quand, avec les erreurs en rouge et un repère pour chaque mise à jour. Cliquez ou faites glisser pour aller à ce moment. Pour la masquer : **⋮ > Affichage > Volume de logs**.
- **Aller à une heure.** Choisissez **Aller à une heure** dans le menu de période, puis indiquez le jour et l'heure.
- **Démarrage du conteneur.** Dans le même menu, **Démarrage du conteneur** va à la première ligne du conteneur que vous lisez, puis à celui d'avant. Plus loin en arrière, **Dernier démarrage** revient au plus récent.
- **Nouveau depuis votre dernière visite.** Après une heure d'absence ou plus, une ligne dans le log montre où vous vous étiez arrêté, et un bouton en haut vous y emmène.
- **Rechercher dans ce log.** La loupe en haut du log ouvre la recherche. Dans la palette de commandes (⌘K ou Ctrl+K), tapez un mot et choisissez **Rechercher dans ce log**.

## La page d'accueil commence par l'essentiel

- **À surveiller** liste les applications en mauvaise santé, qui redémarrent sans cesse ou se sont terminées sur une erreur, et les disques presque pleins.
- **Mises à jour en attente** liste les applications qui ont une image plus récente. Avec les [actions](/fr/guide/actions) activées, mettez-en une ou toutes à jour depuis cet endroit.
- **Applications** a une ligne par application au lieu d'une par conteneur.

Avec Dozzle Cloud relié, **À surveiller** montre aussi ce qu'il a trouvé dans vos logs, et chaque application affiche une courbe de mémoire des dernières 24 heures.

## Partout ailleurs

- **Barre latérale et recherche par application.** Les deux listent chaque application une seule fois, quel que soit son nombre de copies. C'est l'application qui est épinglée.
- **Des alertes qui suivent l'application.** **⋮ > M'alerter à propos de** l'application configure des alertes pour un plantage, un contrôle de santé qui échoue ou une erreur dans les logs. Elles couvrent toutes les copies et restent actives après une mise à jour. Voir [Alertes](/fr/guide/alerts-and-webhooks#alert-for-one-app).
- **Les stacks, groupes, namespaces et hôtes** s'ouvrent dans la même vue de logs, avec le volume de logs, le saut à une heure et la recherche.
- **Configuration sur un seul écran.** Voir l'[Assistant de configuration](/fr/guide/setup-wizard).

## Passer à la v12

Il n'y a rien à migrer. Les paramètres, les épingles, les utilisateurs et les règles d'alerte dans `/data` sont conservés, et aucune variable d'environnement ni aucun label n'a changé.

**Les anciens liens fonctionnent toujours :**

- `/container/<id>` ouvre la page de l'application. Si l'application a plusieurs copies, il ouvre cette copie.
- `/container/<id>/time/<datetime>` ouvre la page de l'application à ce moment.
- `/service/<name>` et `/owner/<name>` ouvrent l'application. Si le nom correspond à plusieurs applications, ils les affichent toutes.
- `/show?name=<name>` ouvre l'application, et accepte maintenant aussi le nom d'un service Compose.
- `/stack/`, `/group/`, `/namespace/`, `/host/`, `/host-group/` et `/merged/` n'ont pas changé.

Dozzle retient dans `/data/app-links.json` à quelle application appartenait chaque conteneur : un lien vers un conteneur remplacé depuis ouvre donc toujours l'application. Sans `/data` sur un volume, ces liens cessent de fonctionner quand Dozzle est recréé. Les liens vers des conteneurs déjà disparus avant la mise à niveau ne peuvent pas être rattachés à une application.

**Ce qui peut vous surprendre :**

- **Le menu ⋮ agit sur toutes les copies.** Sur la page d'une application à plusieurs copies, arrêter et redémarrer s'appliquent à toutes. Pour agir sur une seule, utilisez le menu du nom.
- **Suivre les conteneurs recréés** a disparu des paramètres. La page suit toujours l'application.
- **Conteneurs en execution** dans la barre latérale s'appelle maintenant **Applications**.
- **L'avis de mise à jour a changé de place** : du point sur le menu ⋮ à un bouton à côté de la version, en haut de la page.
- **Les agents de la v11 continuent de fonctionner.** Mettez-les aussi à jour : un agent plus ancien peut ne pas indiquer comment un conteneur arrêté s'est terminé.

## Nouveautés de la v11.6

Le point fort de la v11.6, c'est ce qui se passe une fois qu'un conteneur a disparu. Un conteneur supprimé reste maintenant dans la barre latérale, et si Dozzle Cloud a ses lignes, vous pouvez toujours lire ses logs. Dozzle Cloud pour iPhone et iPad est aussi désormais sur l'App Store.

### Les conteneurs supprimés gardent leurs logs

Jusqu'ici, un `docker rm` ou un redéploiement emportait les logs du conteneur avec lui. Le plantage que vous vouliez examiner avait disparu le temps d'ouvrir Dozzle.

- **Les conteneurs supprimés restent dans la barre latérale.** Avec **Afficher les conteneurs arrêtés** activé, un conteneur supprimé au cours des dernières 24 heures apparaît comme une ligne atténuée dans son groupe (projet compose, stack, namespace), avec son icône d'application et un badge de corbeille. Survolez-le pour voir quand il a été supprimé. Le filtre de la barre latérale les trouve aussi.
- **Ouvrez-en un et lisez ses logs.** Avec Dozzle Cloud relié, la ligne ouvre les logs conservés du conteneur, en lecture seule, à la même URL que celle du conteneur. Un lien qu'on vous a envoyé avant la suppression du conteneur fonctionne toujours. La barre de titre indique comment il s'est terminé : le code de sortie, ou un manque de mémoire. Remontez pour charger des lignes plus anciennes, jusqu'au début de ce que Cloud a gardé.
- **Télécharger et copier.** Le menu propose Download, Copy logs et Copy permanent link, jusqu'à 20 000 lignes.
- **Ça survit à un redémarrage.** Après un redémarrage de Dozzle, il demande à Cloud quels conteneurs ont des logs conservés et liste ceux qui ont disparu, y compris les conteneurs supprimés pendant que Dozzle était arrêté.
- **Les redéploiements ne laissent pas de fantômes.** Quand le même service ou conteneur compose revient, la ligne supprimée disparaît et le lien mène au nouveau.
- **De la recherche au contexte.** Un résultat de recherche Cloud sur un conteneur supprimé propose **Voir dans le contexte**, qui ouvre ses logs à cette ligne.

Sans Cloud, un conteneur supprimé apparaît toujours dans la barre latérale avec la façon dont il s'est terminé, et sa page le dit en une ligne. Les logs sont conservés pour les conteneurs qui transmettent à Cloud, c'est-à-dire tous les conteneurs par défaut. Un conteneur portant le label `dev.dozzle.cloud.min_level=disabled` n'envoie rien, il n'y a donc rien à afficher pour lui. Voir [Vos données](/fr/guide/dozzle-cloud/your-data) et [Relier votre instance](/fr/guide/dozzle-cloud/connecting).

**Afficher les conteneurs arrêtés** s'applique désormais aussi aux stacks, services et groupes Swarm : les tâches arrêtées y apparaissent quand l'option est activée.

### Dozzle Cloud pour iPhone, désormais sur l'App Store

L'app est sur l'App Store pour iPhone et iPad. Ouvrez [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) sur votre iPhone et vous y arrivez directement. Elle est gratuite avec n'importe quel compte Dozzle Cloud.

- **Des alertes push sur lesquelles agir.** Appuyez longuement sur une alerte pour **Restart** le conteneur ou **Mute** ce type d'alerte, sans ouvrir l'app.
- **Logs en direct** pour n'importe quel conteneur, avec les lignes conservées plus anciennes qui se chargent quand vous remontez.
- **Findings, alertes et mises à jour**, dont **Roll Back** pour une mise à jour qui a mal tourné.
- **Interrogez Dozzle Cloud** sur vos conteneurs où que vous soyez, avec des graphiques dans les réponses.
- **Un widget d'écran d'accueil** avec vos findings ouverts, la connexion avec Apple, la prise en charge de l'iPad, et l'app en sept langues.

Voir [App iPhone](/fr/guide/dozzle-cloud/channels#iphone-app-beta) pour l'installation.

### Logs

- **Style de ligne lisible.** Activez **Paramètres > Logs > Style de ligne > Lisible** et une ligne JSON commence par son message en gras et son erreur en rouge. Une requête se lit comme `POST /api/orders 201 35ms`, avec le statut coloré. Tous les autres champs suivent, dans leur ordre d'origine. Les lignes en texte brut ne changent pas.
- **Regrouper les lignes répétées.** Avec **Regrouper les lignes répétées** activé, des lignes consécutives d'un même conteneur qui disent la même chose s'affichent une seule fois avec ×N. Cliquez sur ×N pour déplier la série.
- Les champs `level` et `time` propres à une ligne JSON sont atténués, puisque la ligne affiche déjà les deux.
- Les niveaux numériques de Monolog sont reconnus.
- Remonter dans de longs historiques garde votre position et continue de charger les lignes plus anciennes, regroupées ou non.

### Partout ailleurs

- **Filtrer la barre latérale.** La loupe dans l'en-tête de la barre latérale filtre sur place les conteneurs, services et namespaces. Un groupe qui correspond garde tous ses conteneurs.
- **Mettre à l'échelle un service Swarm** depuis sa vue fusionnée : **⋮ > Mettre à l'échelle le service** fixe le nombre de réplicas, comme `docker service scale`. Ça fonctionne depuis n'importe quel nœud, tant que Dozzle tourne sur au moins un manager.
- **Un seul rail d'icônes sur ordinateur.** Les nouveautés, les règles de notification, les paramètres et votre compte sont passés dans le rail de droite, pour que les vues de logs les aient à un clic.
- **OIDC saute la page de connexion** et va directement chez votre fournisseur. `/login?direct=1` mène toujours à la page.
- Le panneau de chat Dozzle Cloud trace des graphiques de trafic réseau et d'utilisation de l'hôte.
- Les indications de raccourcis affichent Ctrl au lieu de ⌘ quand vous n'êtes pas sur un Mac.
- Les menus au survol restent ouverts après un appui sur les écrans tactiles.
- Traduction en hindi, et plus d'icônes d'applications.

### Corrections et durcissement

- Enregistrer les paramètres de notification ne perd plus de règles ni de webhooks, et un webhook qui échoue à la validation est conservé au lieu d'être abandonné.
- Les flux d'agent se rouvrent après une coupure, et Swarm écarte les pairs qui ont quitté le service.
- Les statistiques, les listes de conteneurs et les envois de notifications restent bornés sous charge.
- Les routes d'écriture exigent du JSON, `pprof` est derrière la connexion, et la protection des webhooks bloque davantage de plages d'adresses internes.
- Podman : une limite `--cpus` et le niveau SELinux survivent à une mise à jour, et les conteneurs d'un pod ne sont pas mis à jour.

### Mise à jour

- **Sans authentification sur un domaine public, le shell disparaît.** Sans fournisseur d'authentification, attach et exec ne répondent plus que sur une IP, `localhost`, un nom à un seul label (`nas`), ou un nom sous `.local`, `.lan`, `.home.arpa`, `.internal` ou `.localhost`. Une installation joignable via quelque chose comme `logs.example.com`, avec l'authentification faite uniquement par un reverse proxy, a besoin de l'[authentification](/fr/guide/authentication) de Dozzle lui-même pour retrouver le shell. Voir [Sécurité](/fr/guide/shell#securite).
- **Les scripts qui font un POST vers Dozzle ont besoin d'un en-tête JSON.** Un simple `curl -X POST` vers une route d'action reçoit maintenant un 415. Ajoutez `-H 'Content-Type: application/json'`. Un onglet de navigateur resté ouvert pendant la mise à jour doit être rechargé avant que ses boutons d'action fonctionnent.
- **OIDC va directement chez le fournisseur.** Utilisez `/login?direct=1` si vous avez besoin de la page de connexion elle-même.
- Avec `--base`, le profileur de débogage passe de `/debug/pprof` à `<base>/debug/pprof`.
