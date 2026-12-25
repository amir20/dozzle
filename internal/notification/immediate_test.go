package notification

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/types"
	"github.com/puzpuzpuz/xsync/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/semaphore"
)

type recordingDispatcher struct {
	mu   sync.Mutex
	sent []types.Notification
}

func (d *recordingDispatcher) Send(_ context.Context, n types.Notification) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sent = append(d.sent, n)
	return nil
}

func (d *recordingDispatcher) snapshot() []types.Notification {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]types.Notification(nil), d.sent...)
}

func managerWithRule(t *testing.T, c container.Container, sub *Subscription) (*Manager, *recordingDispatcher) {
	ctx := t.Context()
	d := &recordingDispatcher{}
	m := &Manager{
		ctx:           ctx,
		listener:      NewContainerLogListener(ctx, []container.ClientService{&shortLivedClient{c: c}}),
		subscriptions: xsync.NewMap[int, *Subscription](),
		dispatchers:   xsync.NewMap[int, dispatcher.Dispatcher](),
		sendSem:       semaphore.NewWeighted(8),
	}
	m.dispatchers.Store(1, d)
	sub.ID, sub.Enabled, sub.DispatcherID, sub.ContainerExpression = 1, true, 1, "true"
	sub.EventCooldowns = xsync.NewMap[string, time.Time]()
	sub.TriggeredContainerIDs = xsync.NewMap[string, struct{}]()
	require.NoError(t, sub.CompileExpressions())
	m.subscriptions.Store(1, sub)
	return m, d
}

func TestProcessLogEvent_cooldown(t *testing.T) {
	for _, tc := range []struct {
		name      string
		immediate bool
		cooldown  int
		want      int
	}{
		{"immediate with a cooldown sends once", true, 60, 1},
		{"immediate with no cooldown sends every match", true, 0, 3},
		{"normal rule with a cooldown sends once", false, 60, 1},
		{"normal rule with no cooldown sends every match", false, 0, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := container.Container{ID: "abc", Name: "app"}
			sub := &Subscription{LogExpression: "true", Immediate: tc.immediate, Cooldown: tc.cooldown}
			m, d := managerWithRule(t, c, sub)

			for range 3 {
				m.processLogEvent(&container.LogEvent{ContainerID: c.ID, Message: "hello"})
			}

			require.Eventually(t, func() bool { return len(d.snapshot()) == tc.want }, time.Second, time.Millisecond)
			time.Sleep(50 * time.Millisecond) // no late extra sends
			sent := d.snapshot()
			require.Len(t, sent, tc.want)
			assert.Equal(t, tc.immediate, sent[0].Subscription.Immediate, "Cloud reads this off the event")
			assert.Equal(t, tc.cooldown, sent[0].Subscription.Cooldown)
			assert.EqualValues(t, tc.want, sub.TriggerCount.Load())
		})
	}
}

// The expression compares plain numbers; the alert that goes out has them as logged.
func TestProcessLogEvent_sendsNumbersAsLogged(t *testing.T) {
	c := container.Container{ID: "abc", Name: "app"}
	m, d := managerWithRule(t, c, &Subscription{LogExpression: "message.price == 10.5"})

	logged := `{"price":10.50,"id":18446744073709551615}`
	fields, err := container.ParseFields([]byte(logged))
	require.NoError(t, err)
	m.processLogEvent(&container.LogEvent{ContainerID: c.ID, Type: container.LogTypeComplex, Message: fields})

	require.Eventually(t, func() bool { return len(d.snapshot()) == 1 }, time.Second, time.Millisecond)
	sent := d.snapshot()[0]
	assert.Equal(t, logged, sent.Detail)
	payload, err := (&dispatcher.WebhookDispatcher{}).Render(sent)
	require.NoError(t, err)
	assert.Contains(t, string(payload), `"message":`+logged)
	templated, err := dispatcher.NewWebhookDispatcher("test", "http://example.com", `{"text":"{{ .Log.Message.price }}"}`, nil)
	require.NoError(t, err)
	payload, err = templated.Render(sent)
	require.NoError(t, err)
	assert.Equal(t, `{"text":"10.5"}`, string(payload))
}
