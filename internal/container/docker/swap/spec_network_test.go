package swap

import (
	"net"
	"net/netip"
	"testing"

	dcontainer "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// networkInspect builds a response shaped like the daemon's, which always fills
// in hostname and ports even when the network mode forbids them. The hostname
// is not derived from the id, so only the network rules can clear it.
func networkInspect(mode string) dcontainer.InspectResponse {
	port, err := network.ParsePort("8080/tcp")
	if err != nil {
		panic(err)
	}

	return dcontainer.InspectResponse{
		ID: "bbbbbbbbbbbb2222222222222222222222222222222222222222222222222222",
		Config: &dcontainer.Config{
			Image:        "nginx:latest",
			Hostname:     "web",
			ExposedPorts: network.PortSet{port: {}},
		},
		HostConfig: &dcontainer.HostConfig{
			NetworkMode:     dcontainer.NetworkMode(mode),
			Links:           []string{"other:alias"},
			DNS:             []netip.Addr{netip.MustParseAddr("1.1.1.1")},
			ExtraHosts:      []string{"example.com:10.0.0.1"},
			PortBindings:    network.PortMap{port: {{HostPort: "8080"}}},
			PublishAllPorts: true,
		},
		NetworkSettings: &dcontainer.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{"bridge": {Aliases: []string{"web"}}},
		},
	}
}

// A container sharing another container's namespace (a VPN sidecar, say)
// cannot declare any of this itself, and cannot be attached to networks.
func TestReplacementSpecContainerNetworkMode(t *testing.T) {
	for _, mode := range []string{"container:abc", "container:some-name"} {
		spec, _ := ReplacementSpec(networkInspect(mode), nil, "web")

		assert.Nil(t, spec.NetworkingConfig, mode)
		assert.Empty(t, spec.Config.Hostname, mode)
		assert.Empty(t, spec.Config.ExposedPorts, mode)
		assert.Empty(t, spec.HostConfig.Links, mode)
		assert.Empty(t, spec.HostConfig.DNS, mode)
		assert.Empty(t, spec.HostConfig.ExtraHosts, mode)
		assert.Empty(t, spec.HostConfig.PortBindings, mode)
		assert.False(t, spec.HostConfig.PublishAllPorts, mode)
	}
}

func TestReplacementSpecHostNetworkMode(t *testing.T) {
	spec, _ := ReplacementSpec(networkInspect("host"), nil, "web")

	assert.Nil(t, spec.NetworkingConfig)
	assert.Equal(t, "web", spec.Config.Hostname)
	assert.Empty(t, spec.HostConfig.Links)
	// Host networking publishes nothing, but the daemon does not reject these.
	assert.NotEmpty(t, spec.Config.ExposedPorts)
}

// An ordinary bridge container keeps everything it was created with.
func TestReplacementSpecBridgeKeepsNetworking(t *testing.T) {
	spec, _ := ReplacementSpec(networkInspect("bridge"), nil, "web")

	require.NotNil(t, spec.NetworkingConfig)
	assert.Equal(t, []string{"web"}, spec.NetworkingConfig.EndpointsConfig["bridge"].Aliases)
	assert.Equal(t, "web", spec.Config.Hostname)
	assert.NotEmpty(t, spec.Config.ExposedPorts)
	assert.NotEmpty(t, spec.HostConfig.PortBindings)
	assert.True(t, spec.HostConfig.PublishAllPorts)
	assert.NotEmpty(t, spec.HostConfig.Links)
}

// A UTS namespace that is not the container's own brings its own hostname,
// whatever the network mode is. Podman spells out "private", Docker leaves it
// empty.
func TestReplacementSpecUTSMode(t *testing.T) {
	for _, mode := range []string{"bridge", "host"} {
		for uts, want := range map[string]string{
			"":              "web",
			"private":       "web",
			"host":          "",
			"container:abc": "",
		} {
			old := networkInspect(mode)
			old.HostConfig.UTSMode = dcontainer.UTSMode(uts)

			spec, _ := ReplacementSpec(old, nil, "web")

			assert.Equal(t, want, spec.Config.Hostname, "network %s, uts %q", mode, uts)
		}
	}
}

// Only the engine's own default, the 12 character id, is dropped. A short name
// like "db" can be the start of an id too.
func TestReplacementSpecHostnameLikeIDPrefix(t *testing.T) {
	old := networkInspect("bridge")
	old.ID = "db" + old.ID[2:]

	old.Config.Hostname = "db"
	spec, _ := ReplacementSpec(old, nil, "web")
	assert.Equal(t, "db", spec.Config.Hostname)

	old.Config.Hostname = old.ID[:12]
	spec, _ = ReplacementSpec(old, nil, "web")
	assert.Empty(t, spec.Config.Hostname)
}

func TestReplacementSpecToleratesMissingConfig(t *testing.T) {
	assert.NotPanics(t, func() {
		ReplacementSpec(dcontainer.InspectResponse{}, nil, "web")
	})
}

// A MAC is pinned only beside a static IP (#5652). Without one, the
// replacement gets a fresh MAC, as a compose recreate would give it.
func TestReplacementSpecKeepsMACWithStaticIP(t *testing.T) {
	mac, err := net.ParseMAC("2e:3a:f4:21:c4:f3")
	require.NoError(t, err)

	pinned := networkInspect("vlan3")
	pinned.NetworkSettings.Networks = map[string]*network.EndpointSettings{"vlan3": {
		IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: netip.MustParseAddr("192.168.3.252")},
		MacAddress: network.HardwareAddr(mac),
	}}
	spec, _ := ReplacementSpec(pinned, nil, "web")
	ep := spec.NetworkingConfig.EndpointsConfig["vlan3"]
	assert.Equal(t, "2e:3a:f4:21:c4:f3", ep.MacAddress.String())
	assert.Equal(t, "192.168.3.252", ep.IPAMConfig.IPv4Address.String())

	dynamic := networkInspect("bridge")
	dynamic.NetworkSettings.Networks = map[string]*network.EndpointSettings{"bridge": {MacAddress: network.HardwareAddr(mac)}}
	spec, _ = ReplacementSpec(dynamic, nil, "web")
	ep = spec.NetworkingConfig.EndpointsConfig["bridge"]
	assert.Empty(t, ep.MacAddress)
}

func TestReplacementSpecSingleNetwork(t *testing.T) {
	spec, extra := ReplacementSpec(networkInspect("bridge"), nil, "web")
	require.NotNil(t, spec.NetworkingConfig)
	assert.Len(t, spec.NetworkingConfig.EndpointsConfig, 1)
	assert.Contains(t, spec.NetworkingConfig.EndpointsConfig, "bridge")
	assert.Empty(t, extra)
}

func TestReplacementSpecMultipleNetworks(t *testing.T) {
	macStatic, err := net.ParseMAC("2e:3a:f4:21:c4:f3")
	require.NoError(t, err)
	macDyn, err := net.ParseMAC("02:42:ac:11:00:09")
	require.NoError(t, err)

	old := networkInspect("net_b")
	old.NetworkSettings.Networks = map[string]*network.EndpointSettings{
		"net_c": {
			Aliases:    []string{"web", "metrics", old.ID[:12]},
			MacAddress: network.HardwareAddr(macDyn),
			DriverOpts: map[string]string{"opt": "val"},
			Links:      []string{"db:db"},
			GwPriority: 5,
			NetworkID:  "runtime-c",
			EndpointID: "ep-c",
		},
		"net_b": {
			Aliases:    []string{"web", old.ID[:12]},
			IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: netip.MustParseAddr("172.20.0.10")},
			MacAddress: network.HardwareAddr(macStatic),
			NetworkID:  "runtime-b",
			EndpointID: "ep-b",
		},
		"net_a": {
			Aliases:    []string{"api", old.ID[:12]},
			IPAMConfig: &network.EndpointIPAMConfig{IPv6Address: netip.MustParseAddr("fd00::10")},
			MacAddress: network.HardwareAddr(macStatic),
			GwPriority: 10,
			NetworkID:  "runtime-a",
			EndpointID: "ep-a",
		},
	}

	spec, extra := ReplacementSpec(old, nil, "web")

	require.NotNil(t, spec.NetworkingConfig)
	assert.Equal(t, dcontainer.NetworkMode("net_b"), spec.HostConfig.NetworkMode)
	assert.Len(t, spec.NetworkingConfig.EndpointsConfig, 1)
	primary := spec.NetworkingConfig.EndpointsConfig["net_b"]
	require.NotNil(t, primary)
	assert.Equal(t, []string{"web"}, primary.Aliases)
	assert.Equal(t, "172.20.0.10", primary.IPAMConfig.IPv4Address.String())
	assert.Equal(t, "2e:3a:f4:21:c4:f3", primary.MacAddress.String())
	assert.Empty(t, primary.NetworkID)
	assert.Empty(t, primary.EndpointID)

	require.Len(t, extra, 2)
	assert.Equal(t, "net_a", extra[0].Name)
	assert.Equal(t, []string{"api"}, extra[0].Endpoint.Aliases)
	assert.Equal(t, "fd00::10", extra[0].Endpoint.IPAMConfig.IPv6Address.String())
	assert.Equal(t, "2e:3a:f4:21:c4:f3", extra[0].Endpoint.MacAddress.String())
	assert.Equal(t, 10, extra[0].Endpoint.GwPriority)
	assert.Empty(t, extra[0].Endpoint.NetworkID)
	assert.Empty(t, extra[0].Endpoint.EndpointID)

	assert.Equal(t, "net_c", extra[1].Name)
	assert.Equal(t, []string{"web", "metrics"}, extra[1].Endpoint.Aliases)
	assert.Empty(t, extra[1].Endpoint.MacAddress, "dynamic MAC without static IP is dropped")
	assert.Equal(t, map[string]string{"opt": "val"}, extra[1].Endpoint.DriverOpts)
	assert.Equal(t, []string{"db:db"}, extra[1].Endpoint.Links)
	assert.Equal(t, 5, extra[1].Endpoint.GwPriority)
	assert.Empty(t, extra[1].Endpoint.NetworkID)
	assert.Empty(t, extra[1].Endpoint.EndpointID)

	// Original inspect endpoints are not mutated.
	assert.Len(t, old.NetworkSettings.Networks["net_c"].Aliases, 3)
	assert.Equal(t, "runtime-a", old.NetworkSettings.Networks["net_a"].NetworkID)
}

func TestReplacementSpecDefaultBridgeFallback(t *testing.T) {
	t.Run("default mode keeps bridge primary when attached", func(t *testing.T) {
		old := networkInspect("default")
		old.NetworkSettings.Networks = map[string]*network.EndpointSettings{
			"alpha":  {Aliases: []string{"web"}},
			"bridge": {Aliases: []string{"web"}},
		}
		spec, extra := ReplacementSpec(old, nil, "web")
		assert.Equal(t, dcontainer.NetworkMode("default"), spec.HostConfig.NetworkMode)
		assert.Equal(t, []string{"bridge"}, keysOf(spec.NetworkingConfig.EndpointsConfig))
		require.Len(t, extra, 1)
		assert.Equal(t, "alpha", extra[0].Name)
	})

	t.Run("default mode without bridge promotes sorted primary", func(t *testing.T) {
		old := networkInspect("default")
		old.NetworkSettings.Networks = map[string]*network.EndpointSettings{
			"zeta":  {Aliases: []string{"web"}},
			"alpha": {Aliases: []string{"web"}},
		}
		spec, extra := ReplacementSpec(old, nil, "web")
		assert.Equal(t, dcontainer.NetworkMode("alpha"), spec.HostConfig.NetworkMode)
		assert.Equal(t, []string{"alpha"}, keysOf(spec.NetworkingConfig.EndpointsConfig))
		require.Len(t, extra, 1)
		assert.Equal(t, "zeta", extra[0].Name)
	})

	t.Run("shared namespace drops all networks", func(t *testing.T) {
		old := networkInspect("container:vpn")
		old.NetworkSettings.Networks = map[string]*network.EndpointSettings{
			"net_a": {},
			"net_b": {},
		}
		spec, extra := ReplacementSpec(old, nil, "web")
		assert.Nil(t, spec.NetworkingConfig)
		assert.Empty(t, extra)
	})
}

func keysOf[K comparable, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
