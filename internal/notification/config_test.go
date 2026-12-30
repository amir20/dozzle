package notification

import (
	"bytes"
	"testing"

	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/types"
	"github.com/puzpuzpuz/xsync/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteConfigKeepsLongExpressionsOnOneLine(t *testing.T) {
	m := &Manager{
		subscriptions: xsync.NewMap[int, *Subscription](),
		dispatchers:   xsync.NewMap[int, dispatcher.Dispatcher](),
	}
	expr := `level == "error" && message contains "connection refused" && message contains "upstream" && name startsWith "api"`
	m.subscriptions.Store(1, &Subscription{ID: 1, Name: "long", LogExpression: expr})

	var buf bytes.Buffer
	require.NoError(t, m.WriteConfig(&buf))

	assert.Contains(t, buf.String(), "logExpression: "+expr+"\n")
}

// A rule that no longer compiles must not cost the user their webhooks, or itself, on the next save.
func TestLoadConfigKeepsDispatchersAndInvalidRule(t *testing.T) {
	ctx := t.Context()
	m := &Manager{
		ctx:           ctx,
		listener:      NewContainerLogListener(ctx, nil),
		statsListener: NewContainerStatsListener(ctx, nil),
		eventListener: NewContainerEventListener(ctx, nil),
		subscriptions: xsync.NewMap[int, *Subscription](),
		dispatchers:   xsync.NewMap[int, dispatcher.Dispatcher](),
	}

	in := `subscriptions:
  - id: 1
    name: broken
    enabled: true
    dispatcherId: 1
    logExpression: 'level == == "error"'
    containerExpression: 'name == "api"'
dispatchers:
  - id: 1
    name: hook
    type: webhook
    url: https://example.com/hook
`
	require.NoError(t, m.LoadConfig(bytes.NewBufferString(in)))

	require.Len(t, m.Dispatchers(), 1)
	subs := m.Subscriptions()
	require.Len(t, subs, 1)
	assert.False(t, subs[0].IsLogAlert())
	assert.Nil(t, subs[0].ContainerProgram)

	var buf bytes.Buffer
	require.NoError(t, m.WriteConfig(&buf))
	assert.Contains(t, buf.String(), "https://example.com/hook")
	assert.Contains(t, buf.String(), `level == == "error"`)
}

// A webhook that stops passing validation, say after an upgrade tightens it,
// must survive the next save instead of silently disappearing from disk.
func TestLoadConfigKeepsInvalidWebhookDisabled(t *testing.T) {
	ctx := t.Context()
	m := &Manager{
		ctx:           ctx,
		listener:      NewContainerLogListener(ctx, nil),
		statsListener: NewContainerStatsListener(ctx, nil),
		eventListener: NewContainerEventListener(ctx, nil),
		subscriptions: xsync.NewMap[int, *Subscription](),
		dispatchers:   xsync.NewMap[int, dispatcher.Dispatcher](),
	}

	in := `dispatchers:
  - id: 1
    name: legacy
    type: webhook
    url: ftp://example.com/hook
`
	require.NoError(t, m.LoadConfig(bytes.NewBufferString(in)))
	require.Len(t, m.Dispatchers(), 1)

	var buf bytes.Buffer
	require.NoError(t, m.WriteConfig(&buf))
	assert.Contains(t, buf.String(), "ftp://example.com/hook")

	d, ok := m.dispatchers.Load(1)
	require.True(t, ok)
	err := d.Send(ctx, types.Notification{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed validation")
}

// Rules of a deleted destination must stay without one after a restart, not send
// to the next destination that is added.
func TestLoadConfigDoesNotReuseIDOfDeletedDestination(t *testing.T) {
	ctx := t.Context()
	m := &Manager{
		ctx:           ctx,
		listener:      NewContainerLogListener(ctx, nil),
		statsListener: NewContainerStatsListener(ctx, nil),
		eventListener: NewContainerEventListener(ctx, nil),
		subscriptions: xsync.NewMap[int, *Subscription](),
		dispatchers:   xsync.NewMap[int, dispatcher.Dispatcher](),
	}

	in := `subscriptions:
  - id: 1
    name: errors
    enabled: true
    dispatcherId: 2
    logExpression: 'level == "error"'
    containerExpression: 'name == "api"'
dispatchers:
  - id: 1
    name: hook
    type: webhook
    url: https://example.com/hook
`
	require.NoError(t, m.LoadConfig(bytes.NewBufferString(in)))

	unrelated, err := dispatcher.NewWebhookDispatcher("unrelated", "https://example.com/unrelated", "", nil)
	require.NoError(t, err)
	assert.Equal(t, 3, m.AddDispatcher(unrelated))

	_, ok := m.getDispatcher(m.Subscriptions()[0].DispatcherID)
	assert.False(t, ok, "the rule sends to the new destination")
}
