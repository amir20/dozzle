package profile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDetectContainer(t *testing.T) {
	noEnv := func(string) string { return "" }
	write := func(t *testing.T, root, name, body string) {
		t.Helper()
		p := filepath.Join(root, name)
		assert.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		assert.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}

	t.Run("bare host", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "proc/1/cgroup", "0::/init.scope\n")
		assert.False(t, detectContainer(root, noEnv))
	})
	t.Run("docker", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, ".dockerenv", "")
		assert.True(t, detectContainer(root, noEnv))
	})
	t.Run("podman", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "run/.containerenv", "")
		assert.True(t, detectContainer(root, noEnv))
	})
	t.Run("kubernetes on cgroup v2", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "proc/1/cgroup", "0::/\n")
		assert.True(t, detectContainer(root, func(k string) string {
			if k == "KUBERNETES_SERVICE_HOST" {
				return "10.96.0.1"
			}
			return ""
		}))
	})
	t.Run("cgroup v1 runtime marker", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "proc/1/cgroup", "12:pids:/kubepods/besteffort/pod1/abc\n")
		assert.True(t, detectContainer(root, noEnv))
	})
}
