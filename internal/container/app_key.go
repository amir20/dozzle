package container

import "strings"

const (
	composeProjectLabel = "com.docker.compose.project"
	composeServiceLabel = "com.docker.compose.service"
	composeOneoffLabel  = "com.docker.compose.oneoff"
	stackLabel          = "com.docker.stack.namespace"
)

// AppKey names the app c is a copy of, which outlives every container that runs it.
// It is also an address: /app/<key> opens the app. The UI works out the same key in
// assets/models/appKey.ts; app_key_cases.json holds both to it.
func AppKey(c Container) string {
	if service := c.Labels[SwarmServiceNameLabel]; service != "" {
		if stack := c.Labels[stackLabel]; stack != "" {
			return "swarm/" + stack + "/" + strings.TrimPrefix(service, stack+"_")
		}
		return "swarm/" + service
	}
	if kind := c.Labels["@k8s.workload.kind"]; kind != "" {
		workload := c.Labels["@k8s.workload.name"]
		key := "k8s/" + c.Labels["@k8s.namespace"] + "/" + workload + "~" + strings.ToLower(kind)
		if inPod := c.ID[strings.LastIndex(c.ID, ":")+1:]; inPod != workload {
			key += "/" + inPod
		}
		return key
	}
	project, service := c.Labels[composeProjectLabel], c.Labels[composeServiceLabel]
	if project != "" && service != "" && !strings.EqualFold(c.Labels[composeOneoffLabel], "true") {
		return c.Host + "/" + project + "/" + service
	}
	return c.Host + "/" + baseName(c.Name)
}

// AppSpansHosts is true for an app whose copies may run on any node.
func AppSpansHosts(key string) bool {
	return strings.HasPrefix(key, "swarm/") || strings.HasPrefix(key, "k8s/")
}
