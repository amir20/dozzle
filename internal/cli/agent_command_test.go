package cli

import (
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/agent"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An agent reads the hub's own flags: unset leaves it to the hub, false refuses,
// and true is the same as unset.
func TestAgentRestrictions(t *testing.T) {
	tests := []struct {
		name string
		args Args
		argv []string
		env  map[string]string
		want agent.Restrictions
	}{
		{name: "unset leaves it to the hub", argv: []string{"agent"}},
		{
			name: "env false refuses",
			argv: []string{"agent"},
			env:  map[string]string{"DOZZLE_ENABLE_ACTIONS": "false", "DOZZLE_ENABLE_SHELL": "false"},
			want: agent.Restrictions{DisableActions: true, DisableShell: true},
		},
		{
			name: "flag false refuses only that one",
			argv: []string{"--enable-shell=false", "agent"},
			want: agent.Restrictions{DisableShell: true},
		},
		{
			name: "true is the same as unset",
			args: Args{EnableActions: true, EnableShell: true},
			argv: []string{"--enable-actions", "agent"},
			env:  map[string]string{"DOZZLE_ENABLE_SHELL": "true"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, agentRestrictions(tt.args, tt.argv, lookupFrom(tt.env)))
		})
	}
}

// The server in front of an agent streams neither its logs nor its stats, so an
// agent that can't stream one of them leaves Cloud without it.
func TestAgentToolDeps_StreamsItsOwnLogsAndStats(t *testing.T) {
	hs := hostservice.NewMultiHostService(&fakeClientManager{
		local: &k8sClientService{fakeClientService{host: container.Host{ID: "agent-id"}}},
	}, time.Second)

	stream := agentToolDeps(Args{}, hs).StreamHostService
	_, ok := stream.(cloud.LogStreamHostService)
	assert.True(t, ok, "an agent must stream its logs")
	stats, ok := stream.(cloud.StatsStreamHostService)
	require.True(t, ok, "an agent must stream its stats")

	samples := make(chan cloud.StatSample, 2)
	stats.SubscribeStats(t.Context(), samples)
	select {
	case s := <-samples:
		assert.Equal(t, "agent-id", s.HostID)
	case <-time.After(2 * time.Second):
		t.Fatal("no stats sample")
	}
}
