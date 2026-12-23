---
title: Kubernetes-Unterstützung
description: Betreibe Dozzle in Kubernetes, um Pod-Logs zu lesen, mit RBAC, Metrics API und Kubelet für Statistiken sowie Pod-Neustarts, Namespaces und Filtern.
sourceHash: fc5eee4b43b9
---

# Kubernetes-Unterstützung

Dozzle unterstützt Kubernetes, sodass du die Logs deiner Kubernetes-Pods ansehen kannst.

## <Icon icon="mdi:package-variant" inline /> Installation mit Helm

Am schnellsten läuft Dozzle in einem Cluster mit dem Helm-Chart. Es legt alles an, was die manuelle Einrichtung unten anlegt, und bindet die Rolle an den Namespace, in den du installierst.

```bash
helm install dozzle oci://ghcr.io/amir20/charts/dozzle --namespace dozzle --create-namespace
```

Die Version des Charts entspricht dem Dozzle-Release. Einstellungen setzt du über `env`, und die zusätzlichen Berechtigungen für Container-Aktionen, die Shell sowie Netzwerk- und Festplattenstatistiken schaltest du mit `rbac.actions`, `rbac.shell` und `rbac.nodeStats` ein:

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

Alle Optionen findest du in der [`values.yaml`](https://github.com/amir20/dozzle/blob/main/charts/dozzle/values.yaml).

## <Icon icon="mdi:kubernetes" inline /> Kubernetes einrichten

Für die Einrichtung von Dozzle in Kubernetes kannst du die folgende YAML-Konfiguration mit `DOZZLE_MODE=k8s` verwenden. Sie enthält ein Deployment und einen Service, um Dozzle bereitzustellen.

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
# ReadWriteOnce zusammen mit der Recreate-Strategie führt dazu, dass Cloud-Konfiguration
# und Benachrichtigungsregeln während eines Pod-Rollouts kurz nicht verfügbar sind (der
# neue Pod kann erst mounten, wenn der alte freigibt). Für Konfigurationspersistenz ohne
# Ausfall nimmst du eine ReadWriteMany-Storage-Class (NFS, CephFS usw.) und stellst die
# Strategie unten auf RollingUpdate um.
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

Diese Konfiguration legt ein Service Account, eine Cluster Role und ein Cluster Role Binding an, damit Dozzle auf die nötigen Kubernetes-Ressourcen zugreifen kann. Außerdem erzeugt sie ein Deployment für Dozzle und stellt es über einen Service bereit.

> [!WARNING]
> Wenn du das mit einem GitOps-Werkzeug (etwa Flux CD oder Argo CD) in einem anderen Namespace als `default` ausrollst, denk daran, den **Namespace** im **Subject des ClusterRoleBinding** anzupassen.

Alle übrigen Funktionen werden ebenfalls unterstützt, darunter Authentifizierung, Filter und mehr. Du kannst dieselben Umgebungsvariablen wie unter Docker verwenden, um Dozzle in Kubernetes zu konfigurieren.

> [!NOTE]
> Dozzle in Kubernetes ist eine neue Funktion und hat gegenüber der Docker-Variante möglicherweise noch Einschränkungen. Nutze bitte diese [Diskussion](https://github.com/amir20/dozzle/discussions/3614), um Probleme oder Verbesserungsvorschläge zu melden.

## <Icon icon="mdi:chart-line" inline /> Metrics-API

Dozzle nutzt die [Kubernetes Metrics API](https://github.com/kubernetes-sigs/metrics-server), um Informationen zur Ressourcennutzung abzurufen. Die API lässt sich mit folgendem Befehl installieren:

```bash
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
```

Ob die API läuft, prüfst du mit diesem Befehl:

```bash
kubectl top pod
```

Ohne sie funktionieren die Logs trotzdem, CPU und Arbeitsspeicher bleiben dann leer.

Der Speicherbalken misst die Nutzung am Speicherlimit des Containers. Ein Container ohne Limit wird, wie bei Docker, am Arbeitsspeicher seines Nodes gemessen.

## <Icon icon="mdi:harddisk" inline /> Netzwerk und Festplatte

Die Metrics API liefert keine Netzwerk- oder Festplattenwerte. Dozzle kann sie vom Kubelet jedes Nodes lesen (`/stats/summary`), also von derselben Stelle, die auch metrics-server nutzt. Das ist optional: Füge diese Regel zur ClusterRole hinzu, dann erscheinen die Spalten für Netzwerk und Festplatte.

```yaml
- apiGroups: [""]
  resources: ["nodes/stats"]
  verbs: ["get"]
```

Netzwerk wird pro Pod gezählt, daher erscheint der Traffic des Pods bei dem Container, dessen Name alphabetisch zuerst kommt, und die übrigen Container zeigen keinen. Festplatte ist die beschreibbare Schicht des Containers plus die PVCs und `emptyDir`-Volumes, die er einbindet.

Dozzle ruft jedes Kubelet direkt über die interne IP des Nodes auf (Port 10250), nie über den Node-Proxy des API-Servers. Dafür wäre `nodes/proxy` nötig, und diese Berechtigung erlaubt exec in jeden Container. Das Serving-Zertifikat des Kubelets muss von der Cluster-CA signiert sein, wie bei k3s. Wo Kubelets selbstsignierte Zertifikate verwenden (Standard bei kubeadm, kind), bleiben die Spalten ausgeblendet und Dozzle protokolliert einmal den Grund.

## <Icon icon="mdi:restart" inline /> Container-Aktionen

Mit `DOZZLE_ENABLE_ACTIONS=true` kann Dozzle einen Container neu starten. Kubernetes kennt kein Stoppen oder Starten eines einzelnen Containers, deshalb ist Neustarten die einzige Aktion. Dozzle startet neu, indem es den Pod löscht, damit sein Controller (ein Deployment, StatefulSet, DaemonSet oder Job) einen neuen anlegt, genau wie bei `kubectl delete pod`. Ein Pod ohne Controller wird nie gelöscht. Auch der Pod eines beendeten Jobs nicht, denn nichts würde ihn ersetzen und seine Logs gingen verloren.

Zum Löschen von Pods braucht Dozzle eine Berechtigung, die die schreibgeschützte Rolle oben nicht vergibt. Ergänze diese Regel in der ClusterRole:

```yaml
- apiGroups: [""]
  resources: ["pods"]
  verbs: ["delete"]
```

### Rollout-Neustart

Für einen Workload mit mehreren Replikas ist es das falsche Werkzeug, Pods einzeln neu zu starten. Ein Container, der zu einem Deployment, StatefulSet oder DaemonSet gehört, bekommt in seinem Menü zusätzlich die Aktion **Deployment neu starten** (bzw. StatefulSet oder DaemonSet), und dieselbe Aktion steht im Menü der zusammengeführten Ansicht des Workloads in der Seitenleiste. Sie macht dasselbe wie `kubectl rollout restart`: Der Controller ersetzt alle Pods nach der Rollout-Strategie des Workloads, `maxUnavailable` wird also eingehalten. Ein Pod mit `imagePullPolicy: Always` lädt dabei sein Image neu, so bekommt ein `:latest`-Tag ein neues Image.

Jobs, CronJobs und eigenständige ReplicaSets lassen sich nicht ausrollen, deshalb erscheint die Aktion bei ihnen nicht. Wie jede andere Aktion erreicht sie nur Workloads, deren Pods die Filter von Dozzle passieren.

Für den Rollout braucht Dozzle die Berechtigung, den Workload zu patchen. Füge diese Regel zur ClusterRole hinzu:

```yaml
- apiGroups: ["apps"]
  resources: ["deployments", "statefulsets", "daemonsets"]
  verbs: ["patch"]
```

### Shell-Zugriff

Eine [Shell](/de/guide/shell) braucht neben `DOZZLE_ENABLE_SHELL=true` eine weitere Berechtigung. Setze `rbac.shell` im Helm-Chart oder füge der ClusterRole diese Regel hinzu:

```yaml
- apiGroups: [""]
  resources: ["pods/exec", "pods/attach"]
  verbs: ["create"]
```

## <Icon icon="mdi:filter-variant" inline /> Namespaces und Filter

### Namespaces

Standardmäßig überwacht Dozzle alle Namespaces im Cluster. Willst du Dozzle auf einen bestimmten Namespace beschränken, setze die Umgebungsvariable `DOZZLE_NAMESPACE` auf dessen Namen.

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
> Dozzle unterstützt mehrere Namespaces, du kannst die Umgebungsvariable `DOZZLE_NAMESPACE` auf eine kommagetrennte Liste von Namespaces setzen. Sind mehrere Namespaces angegeben, überwacht Dozzle jeden einzeln und führt die Ergebnisse zusammen.

### Labels und Filter

`DOZZLE_FILTER` verhält sich ähnlich wie Docker-Filter. Mit der Umgebungsvariable `DOZZLE_FILTER` kannst du den Umfang von Dozzle einschränken. Zum Beispiel, um nur auf `env=prod` einzugrenzen:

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
