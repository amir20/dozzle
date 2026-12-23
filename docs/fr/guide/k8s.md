---
title: Prise en charge de Kubernetes
description: Exécutez Dozzle dans Kubernetes pour consulter les logs des pods, avec la configuration RBAC, Metrics API et kubelet pour les statistiques, les redémarrages, namespaces et filtres.
sourceHash: fc5eee4b43b9
---

# Prise en charge de Kubernetes

Dozzle prend en charge Kubernetes, ce qui vous permet de consulter les logs de vos pods Kubernetes.

## <Icon icon="mdi:package-variant" inline /> Installation avec Helm

Le moyen le plus rapide de lancer Dozzle dans un cluster est le chart Helm. Il crée tout ce que crée l'installation manuelle ci-dessous, et lie le rôle au namespace dans lequel vous l'installez.

```bash
helm install dozzle oci://ghcr.io/amir20/charts/dozzle --namespace dozzle --create-namespace
```

La version du chart suit celle de Dozzle. Les réglages passent par `env`, et les permissions supplémentaires pour les actions sur les conteneurs, le shell et les statistiques réseau et disque s'activent avec `rbac.actions`, `rbac.shell` et `rbac.nodeStats` :

```yaml
# values.yaml
env:
  - name: DOZZLE_ENABLE_ACTIONS
    value: "true"
rbac:
  actions: true
  nodeStats: true
ingress:
  enabled: true
  hosts:
    - host: dozzle.example.com
      paths:
        - path: /
          pathType: Prefix
```

Toutes les options sont dans [`values.yaml`](https://github.com/amir20/dozzle/blob/main/charts/dozzle/values.yaml).

## <Icon icon="mdi:kubernetes" inline /> Installation dans Kubernetes

Pour installer Dozzle dans Kubernetes, utilisez la configuration YAML suivante avec `DOZZLE_MODE=k8s`. Cette configuration comprend un déploiement et un service pour exposer Dozzle.

```yaml
# rbac.yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: pod-viewer
---
# clusterrole.yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: pod-viewer-role
rules:
  - apiGroups: [""]
    resources: ["pods", "pods/log", "nodes"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["namespaces"]
    resourceNames: ["kube-system"]
    verbs: ["get"]
  - apiGroups: ["apps"]
    resources: ["deployments", "replicasets", "daemonsets", "statefulsets"]
    verbs: ["get"]
  - apiGroups: ["batch"]
    resources: ["jobs", "cronjobs"]
    verbs: ["get"]
  - apiGroups: ["metrics.k8s.io"]
    resources: ["pods"]
    verbs: ["get", "list"]
---
# clusterrolebinding.yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: pod-viewer-binding
subjects:
  - kind: ServiceAccount
    name: pod-viewer
    namespace: default
roleRef:
  kind: ClusterRole
  name: pod-viewer-role
  apiGroup: rbac.authorization.k8s.io
---
# pvc.yaml
# ReadWriteOnce combiné à la stratégie Recreate signifie que la configuration cloud
# et les règles de notification deviennent brièvement indisponibles pendant le
# redéploiement des pods (le nouveau pod ne peut pas monter le volume tant que
# l'ancien ne l'a pas libéré). Pour une persistance sans interruption, utilisez une
# classe de stockage ReadWriteMany (NFS, CephFS, etc.) et passez la stratégie
# ci-dessous à RollingUpdate.
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: dozzle-data
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 1Gi
---
# deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: dozzle
spec:
  selector:
    matchLabels:
      app: dozzle
  strategy:
    type: Recreate
  template:
    metadata:
      labels:
        app: dozzle
    spec:
      serviceAccountName: pod-viewer
      containers:
        - name: dozzle
          image: amir20/dozzle:latest
          ports:
            - containerPort: 8080
          env:
            - name: DOZZLE_MODE
              value: "k8s"
          volumeMounts:
            - name: data
              mountPath: /data
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: dozzle-data
---
# service.yaml
apiVersion: v1
kind: Service
metadata:
  name: dozzle-service
spec:
  type: ClusterIP
  selector:
    app: dozzle
  ports:
    - port: 8080
      targetPort: 8080
      protocol: TCP
```

Cette configuration crée un compte de service, un cluster role et un cluster role binding pour permettre à Dozzle d'accéder aux ressources Kubernetes nécessaires. Elle crée également un déploiement pour Dozzle et l'expose via un service.

> [!WARNING]
> Si vous déployez ceci avec un outil GitOps (comme Flux CD ou Argo CD) dans un namespace autre que `default`, pensez à changer le **namespace** dans le **Subject du ClusterRoleBinding**

Toutes les autres fonctionnalités sont aussi prises en charge, y compris l'authentification, le filtrage, etc. Vous pouvez utiliser les mêmes variables d'environnement que sous Docker pour configurer Dozzle dans Kubernetes.

> [!NOTE]
> Dozzle dans Kubernetes est une fonctionnalité récente qui peut présenter quelques limites par rapport à la version Docker. Utilisez cette [discussion](https://github.com/amir20/dozzle/discussions/3614) pour signaler des problèmes ou proposer des améliorations.

## <Icon icon="mdi:chart-line" inline /> API Metrics

Dozzle s'appuie sur l'[API Metrics de Kubernetes](https://github.com/kubernetes-sigs/metrics-server) pour récupérer les informations d'utilisation des ressources. Cette API peut être installée avec la commande suivante :

```bash
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
```

Pour vérifier que l'API fonctionne, exécutez la commande suivante :

```bash
kubectl top pod
```

Sans elle, les logs fonctionnent quand même, et le CPU et la mémoire restent vides.

La barre de mémoire mesure l'utilisation par rapport à la limite mémoire du conteneur. Un conteneur sans limite est mesuré par rapport à la mémoire de son nœud, comme le fait Docker.

## <Icon icon="mdi:harddisk" inline /> Réseau et disque

La Metrics API ne fournit aucune donnée réseau ni disque. Dozzle peut les lire depuis le kubelet de chaque nœud (`/stats/summary`), là où metrics-server les lit aussi. C'est optionnel : ajoutez cette règle au ClusterRole et les colonnes réseau et disque apparaissent.

```yaml
- apiGroups: [""]
  resources: ["nodes/stats"]
  verbs: ["get"]
```

Le réseau est compté par pod, donc le trafic du pod s'affiche sur le conteneur dont le nom vient en premier dans l'ordre alphabétique et ses autres conteneurs n'en affichent aucun. Le disque correspond à la couche inscriptible du conteneur plus les PVC et volumes `emptyDir` qu'il monte.

Dozzle appelle chaque kubelet directement sur l'IP interne du nœud (port 10250), jamais via le proxy de nœuds de l'API server. Cela demanderait `nodes/proxy`, qui permet un exec dans n'importe quel conteneur. Le certificat du kubelet doit être signé par la CA du cluster, comme sur k3s. Là où les kubelets utilisent des certificats auto-signés (par défaut avec kubeadm, kind), les colonnes restent masquées et Dozzle journalise la raison une fois.

## <Icon icon="mdi:restart" inline /> Actions sur les conteneurs

Avec `DOZZLE_ENABLE_ACTIONS=true`, Dozzle peut redémarrer un conteneur. Kubernetes ne permet pas d'arrêter ou de démarrer un conteneur seul, le redémarrage est donc la seule action. Dozzle redémarre en supprimant le pod pour que son contrôleur (un Deployment, StatefulSet, DaemonSet ou Job) en crée un nouveau, comme avec `kubectl delete pod`. Un pod sans contrôleur n'est jamais supprimé. Le pod d'un Job terminé non plus, car rien ne le remplacerait et ses logs seraient perdus.

Supprimer des pods demande une permission que le rôle en lecture seule ci-dessus n'accorde pas. Ajoutez cette règle au ClusterRole :

```yaml
- apiGroups: [""]
  resources: ["pods"]
  verbs: ["delete"]
```

### Redémarrage progressif

Redémarrer les pods un par un n'est pas le bon outil pour un workload à plusieurs réplicas. Un conteneur qui appartient à un Deployment, un StatefulSet ou un DaemonSet propose aussi l'action **Redémarrer Deployment** (ou StatefulSet, ou DaemonSet) dans son menu, et la même action figure dans le menu de la vue fusionnée du workload dans la barre latérale. Elle fait la même chose que `kubectl rollout restart` : le contrôleur remplace tous les pods selon la stratégie de déploiement du workload, donc `maxUnavailable` est respecté. Un pod en `imagePullPolicy: Always` retélécharge son image au passage, c'est ainsi qu'un tag `:latest` récupère une nouvelle image.

Les Jobs, les CronJobs et les ReplicaSets isolés ne peuvent pas être redéployés, l'action n'apparaît donc pas pour eux. Comme toutes les autres actions, elle ne s'applique qu'aux workloads dont les pods passent les filtres de Dozzle.

Le redéploiement nécessite le droit de patcher le workload. Ajoutez cette règle au ClusterRole :

```yaml
- apiGroups: ["apps"]
  resources: ["deployments", "statefulsets", "daemonsets"]
  verbs: ["patch"]
```

### Accès au shell

Un [shell](/fr/guide/shell) demande une permission de plus, en plus de `DOZZLE_ENABLE_SHELL=true`. Activez `rbac.shell` dans le chart Helm, ou ajoutez cette règle au ClusterRole :

```yaml
- apiGroups: [""]
  resources: ["pods/exec", "pods/attach"]
  verbs: ["create"]
```

## <Icon icon="mdi:filter-variant" inline /> Namespaces et filtres

### Namespaces

Par défaut, Dozzle surveille tous les namespaces du cluster. Si vous voulez restreindre Dozzle à un namespace précis, définissez la variable d'environnement `DOZZLE_NAMESPACE` avec le nom du namespace.

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: dozzle
spec:
  selector:
    matchLabels:
      app: dozzle
  template:
    metadata:
      labels:
        app: dozzle
    spec:
      serviceAccountName: pod-viewer
      containers:
        - name: dozzle
          image: amir20/dozzle:latest
          ports:
            - containerPort: 8080
          env:
            - name: DOZZLE_MODE
              value: "k8s"
            - name: DOZZLE_NAMESPACE
              value: "default"
```

> [!NOTE]
> Dozzle gère plusieurs namespaces : vous pouvez définir la variable d'environnement `DOZZLE_NAMESPACE` avec une liste de namespaces séparés par des virgules. Quand plusieurs namespaces sont indiqués, Dozzle surveille chacun séparément et combine les résultats.

### Labels et filtres

`DOZZLE_FILTER` se comporte comme les filtres Docker. Vous pouvez limiter la portée de Dozzle avec la variable d'environnement `DOZZLE_FILTER`. Par exemple, pour se limiter à `env=prod` :

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: dozzle
spec:
  selector:
    matchLabels:
      app: dozzle
  template:
    metadata:
      labels:
        app: dozzle
    spec:
      serviceAccountName: pod-viewer
      containers:
        - name: dozzle
          image: amir20/dozzle:latest
          ports:
            - containerPort: 8080
          env:
            - name: DOZZLE_MODE
              value: "k8s"
            - name: DOZZLE_FILTER
              value: "env=prod"
```
