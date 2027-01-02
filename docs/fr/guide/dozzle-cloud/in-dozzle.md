---
title: Dans votre Dozzle
description: Ce qui change dans votre propre Dozzle une fois relié à Dozzle Cloud, notamment les questions sur vos logs, l'historique des métriques et les alertes qui survivent à un rechargement.
sourceHash: 7ac47dedf82c
---

# Dans votre Dozzle

Ce qui change dans votre propre Dozzle une fois qu'une instance est [reliée](/fr/guide/dozzle-cloud/connecting). Tout ce qui suit vit dans l'interface Dozzle que vous utilisez déjà, à côté des logs concernés, et non sur un site séparé qu'il faudrait aller consulter.

## Rien de local n'est verrouillé

Dozzle ne perd aucune fonction quand Cloud n'est pas configuré. Les alertes se déclenchent toujours, s'insèrent toujours dans le flux de logs et atteignent toujours vos webhooks. Ce que la liaison ajoute, c'est la **mémoire** : la même alerte est encore là après un rechargement, après un redémarrage, et une semaine plus tard.

C'est toute la frontière entre les deux. Dozzle possède le conteneur qui est devant vous et sait agir dessus. Cloud possède ce qui relève de l'historique, ce qui traverse plusieurs instances, et ce qui appartient au compte.

## Le tiroir Dozzle Cloud

Constats, Alertes, Demander et Métriques sont des onglets d'un même tiroir qui s'ouvre par la droite. Il n'existe que si Cloud est relié, et alors sur toutes les pages.

Une bande d'icônes sur le bord droit permet de le trouver : chaque icône ouvre son onglet dans le tiroir. Le fait de masquer la bande est mémorisé, et un petit onglet sur le bord la ramène, comme la barre latérale se replie de l'autre côté. Sur un téléphone, il n'y a pas de bande : le tiroir s'ouvre en plein écran depuis la barre d'outils ou la palette de commandes.

Le tiroir recouvre les logs tant qu'il est ouvert : tout ce qui, à l'intérieur, renvoie au flux (montrer les lignes, un moment sur un graphique) le ferme d'abord, puis fait défiler le flux jusque-là. <kbd>Esc</kbd> le ferme.

Sur une page qui affiche des conteneurs, Alertes et Métriques portent sur ceux-ci. Sur la page d'accueil ou dans les réglages, Alertes couvre tous les conteneurs et Métriques affiche tous les hôtes.

### <Icon icon="mdi:message-outline" inline /> Demander

Une question sur ce que vous regardez. Sur une vue de logs, on y répond à partir des logs qu'elle contient ; sur toute autre page, à partir de l'instance entière. Au-dessus du champ de saisie figure ce qui part avec la question : quels conteneurs ou quel hôte sont dans la vue, combien de lignes, et la ligne de log que vous avez désignée si vous êtes parti du menu d'une ligne. Rien n'est envoyé en silence.

Les réponses se terminent dans Dozzle plutôt que par un lien vers l'extérieur. Quand la réponse porte sur un moment précis, l'action conduit votre propre flux jusqu'à lui.

Ouvrez-le depuis le bouton **Demander** à côté de la barre de recherche, avec <kbd>⇧</kbd><kbd>⌘</kbd><kbd>K</kbd> sur n'importe quelle page, en appuyant sur <kbd>.</kbd> dans les logs d'un conteneur, depuis le menu du conteneur, ou depuis une ligne de log. Dans la palette <kbd>⌘</kbd><kbd>K</kbd>, une requête qui ressemble à une question place **Demander** en premier, pour que <kbd>Enter</kbd> l'envoie, et <kbd>⇧</kbd><kbd>⌘</kbd><kbd>↵</kbd> pose la question depuis n'importe quelle ligne. Sous Windows et Linux, <kbd>Ctrl</kbd> remplace <kbd>⌘</kbd>.

### <Icon icon="mdi:chart-line" inline /> Métriques

Dozzle garde 300 échantillons dans le navigateur et rien derrière : « est-ce que c'était comme ça il y a une heure ? » n'a donc pas de réponse locale. Ce panneau relit les échantillons que votre instance envoie depuis le début : CPU, mémoire, réseau et disque sur les dernières 1 h, 6 h ou 24 h. Chaque barre est une moyenne, avec l'échantillon le plus haut tracé en transparence derrière elle, pour qu'un pic bref reste visible quelle que soit la longueur de la fenêtre, et survoler n'importe quel graphique les relit tous au même instant. Réseau et disque additionnent ce qui est sorti et ce qui est entré sur la fenêtre. Pro ajoute une fenêtre de 7 jours.

Sur une page sans conteneur, l'onglet affiche plutôt tous les hôtes : CPU et mémoire, avec les conteneurs de chaque hôte additionnés, sur les mêmes fenêtres. La mémoire est tracée par rapport au total de l'hôte quand Dozzle le connaît. La somme CPU se lit comme la charge de l'hôte pour les conteneurs sans limite CPU ; un conteneur qui a une limite est mesuré par rapport à cette limite, si bien que sur un tel hôte la somme peut paraître élevée.

### <Icon icon="mdi:bell-outline" inline /> Alertes

Ce qui s'est déclenché sur les conteneurs actuellement dans la vue. La page [notifications](/fr/guide/alerts-and-webhooks) répond à la même question pour toute l'instance ; cet onglet se limite à ce qui est à l'écran, et c'est la seule raison qui lui vaut une place dans Dozzle. L'ouvrir éteint la pastille non lue sur la cloche.

## Sur la page d'accueil et la page d'une application

- **Page d'accueil :** les constats ouverts s'affichent à côté des applications qui demandent votre attention, et la liste des applications montre la mémoire de chacune sur les dernières 24 heures.
- **Page d'une application :** les logs des conteneurs supprimés restent dans le même défilement, et la bande de volume au-dessus du log remonte aussi loin que ce que Cloud a conservé.

## Des alertes qui survivent au rechargement

Une fois les alertes mémorisées, elles apparaissent à trois endroits de plus :

- **Sur la règle qui les a déclenchées**, de sorte qu'une règle écrite il y a des mois se juge à ce qu'elle a réellement attrapé.
- **En pastille sur la ligne de l'application** dans la liste de la page d'accueil, colorée selon la gravité. Un clic ouvre un petit panneau avec le titre, le niveau, l'heure de déclenchement, le nombre d'événements regroupés et un résumé d'une ligne.
- **Dans la liste d'activité** de la page notifications, filtrable et lisible longtemps après la disparition de la notification éphémère.

## « Montre-moi les lignes »

Chacune de ces surfaces se termine par la même action, et elle y est toujours l'action principale.

**Montre-moi les lignes** ouvre la page de l'application au moment décrit par l'alerte ou le constat, la ligne exacte surlignée et le terme de recherche déjà rempli. Les alertes de métrique et d'événement ne portent aucune ligne de log : elles arrivent donc sur le moment plutôt que sur une ligne.

C'est le seul geste que Dozzle peut faire et que Cloud ne peut pas, et c'est bien pour cela que ces panneaux vivent dans Dozzle. Les liens sortants restent réservés à ce que Cloud fait vraiment mieux : facturation et clés d'API, archive des rapports, synthèses entre instances, et transcriptions d'enquêtes complètes.

## Constats

Les constats ne sont pas des alertes. Une alerte est une règle que vous avez écrite ; un constat est quelque chose que Cloud a remarqué sans qu'aucune règle ne le couvre. Les deux ne sont jamais listés côte à côte, et la surface des constats n'existe que si Cloud est configuré, plutôt que de rester dans la navigation comme une publicité permanente.

Voir [Dozzle Cloud](/fr/guide/dozzle-cloud) pour ce que couvrent les constats selon le forfait.

## Tout désactiver

Délier l'instance retire toutes les surfaces de cette page et laisse Dozzle exactement tel qu'il était : les alertes se déclenchent toujours, apparaissent toujours dans le flux, et sont oubliées au rechargement. Voir [Vos données](/fr/guide/dozzle-cloud/your-data) pour ce qui cesse de quitter votre hôte.
