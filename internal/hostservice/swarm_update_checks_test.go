package hostservice

import (
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
)

type nodeEngine struct {
	container.Client
	id string
}

func (e nodeEngine) Host() container.Host { return container.Host{ID: e.id} }

// Each host is checked by exactly one node, or one new image alerts once per node.
func TestSwarm_OneNodeChecksEachHost(t *testing.T) {
	nodes := []string{"a", "b", "c"}
	clients := map[string]container.ClientService{}
	for _, id := range nodes {
		clients[id] = nil
	}
	for _, host := range []string{"a", "b", "c", "agent"} {
		var by []string
		for _, id := range nodes {
			if (&SwarmClientManager{localClient: nodeEngine{id: id}, clients: clients}).checksHost(host) {
				by = append(by, id)
			}
		}
		want := host
		if host == "agent" {
			want = "a"
		}
		assert.Equal(t, []string{want}, by, host)
	}
}
