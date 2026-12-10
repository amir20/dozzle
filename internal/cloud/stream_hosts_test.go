package cloud

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The log and stats streamers walk StreamHostService when it is set, and fall
// back to HostService otherwise (an agent, whose host service is its own host).
func TestToolDeps_StreamHosts(t *testing.T) {
	fleet := &fakeHostService{}
	local := &fakeHostService{}

	assert.Same(t, fleet, ToolDeps{HostService: fleet}.streamHosts())
	assert.Same(t, local, ToolDeps{HostService: fleet, StreamHostService: local}.streamHosts())
}
