package cli

import (
	"testing"

	"github.com/amir20/dozzle/internal/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentApplyConfig(t *testing.T) {
	never, older, some, server := int64(0), int64(4), int64(5), int64(-1)
	h := &persistingNotificationHandler{}
	applies := func(kind notification.ConfigKind, version *int64) bool {
		applied := false
		require.NoError(t, h.ApplyConfig(kind, version, nil, false, func() error {
			applied = true
			return nil
		}))
		return applied
	}

	assert.True(t, applies(notification.CloudLinkConfig, &never), "a config left from before this start is cleared")
	assert.True(t, applies(notification.CloudLinkConfig, &some))
	assert.False(t, applies(notification.CloudLinkConfig, &never), "a node that just joined clears nothing")
	assert.False(t, applies(notification.CloudLinkConfig, &older), "a node that was away brings nothing back")
	assert.True(t, applies(notification.CloudLinkConfig, &some), "a replay after a reconnect is taken")
	assert.True(t, applies(notification.RulesConfig, &never), "the two configs are told apart")
	assert.True(t, applies(notification.CloudLinkConfig, &server), "a server outside a swarm is always obeyed")
	assert.True(t, applies(notification.CloudLinkConfig, &older))
	assert.True(t, applies(notification.CloudLinkConfig, nil), "so is one from before versions")
}
