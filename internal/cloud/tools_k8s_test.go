package cloud

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Kubernetes can only restart, so the other actions were offered and always failed.
func TestAvailableTools_RestartOnly(t *testing.T) {
	deps := ToolDeps{EnableActions: true, RestartOnly: true}
	names := map[string]bool{}
	for _, tool := range AvailableTools(deps) {
		names[tool.Name] = true
	}

	assert.True(t, names[toolRestartContainer])
	assert.True(t, names[toolCreateLogNotification], "alerts are not container actions")
	for _, name := range []string{toolStartContainer, toolStopContainer, toolRemoveContainer, toolUpdateContainer, toolRollbackContainer} {
		assert.False(t, names[name], name)
		_, err := executeTool(t.Context(), name, `{}`, deps)
		assert.ErrorContains(t, err, "not available on Kubernetes")
	}
}

// pod:redis is a prefix of pod:redis-exporter, so an exact id matched both and the
// strict resolver refused to act on either.
func TestMatchesID_KubernetesIDsAreExact(t *testing.T) {
	redis, exporter := "default:cache-0:redis", "default:cache-0:redis-exporter"
	require.True(t, matchesID(redis, redis))
	assert.False(t, matchesID(exporter, redis))
	assert.Equal(t, exporter, shortID(exporter))
	assert.True(t, matchesID("0123456789abcdef", "0123456789ab"), "docker ids still match short")
}
