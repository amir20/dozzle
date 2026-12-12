package profile

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// InContainer reports whether Dozzle runs inside a container. Detection is
// heuristic, which is all the kernel exposes: Docker's and Podman's marker files,
// the env var every Kubernetes pod gets, and the init cgroup under cgroup v1.
var InContainer = sync.OnceValue(func() bool {
	return detectContainer("/", os.Getenv)
})

func detectContainer(root string, getenv func(string) string) bool {
	for _, marker := range []string{".dockerenv", "run/.containerenv"} { // docker, podman
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			return true
		}
	}
	// containerd and CRI-O pods have no marker file, and cgroup v2 hides the runtime.
	if getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	if b, err := os.ReadFile(filepath.Join(root, "proc/1/cgroup")); err == nil {
		s := string(b)
		for _, marker := range []string{"docker", "kubepods", "containerd", "lxc", "buildkit", "libpod"} {
			if strings.Contains(s, marker) {
				return true
			}
		}
	}
	return false
}
