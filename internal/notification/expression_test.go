package notification

import (
	"testing"
	"time"

	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSlowExpressionIsStopped(t *testing.T) {
	for _, expression := range []string{
		`let r = 1..900000; all(r, all(r, # > 0))`,
		`let r = 1..900000; all(r, sum(r) > #)`,
	} {
		s := &Subscription{LogExpression: expression}
		require.NoError(t, s.CompileExpressions())

		start := time.Now()
		assert.False(t, s.MatchesLog(types.NotificationLog{Message: "hi"}))
		assert.Less(t, time.Since(start), 10*time.Second)

		// Not run again, so it can't hold up everyone else's log alerts.
		start = time.Now()
		assert.False(t, s.MatchesLog(types.NotificationLog{Message: "hi"}))
		assert.Less(t, time.Since(start), 100*time.Millisecond)
	}
}

func TestLoopsStillMatch(t *testing.T) {
	s := &Subscription{
		ContainerExpression: `any(keys(labels), # startsWith "app") && name == "web"`,
		LogExpression:       `any(message.items, any(.tags, # == "x")) && message.status in 500..599`,
		MetricExpression:    `any(mounts, .usedPercent >= 85) && count(mounts, true) == 1`,
		EventExpression:     `name == "die" && attributes["exitCode"] != "0"`,
	}
	require.NoError(t, s.CompileExpressions())

	assert.True(t, s.MatchesContainer(types.NotificationContainer{Name: "web", Labels: map[string]string{"app.x": "1"}}))
	assert.True(t, s.MatchesLog(types.NotificationLog{Message: map[string]any{
		"status": 503, "items": []any{map[string]any{"tags": []any{"y", "x"}}},
	}}))
	assert.True(t, s.MatchesMetric(types.NotificationStat{Mounts: []types.NotificationMount{{UsedPercent: 90}}}))
	assert.True(t, s.MatchesEvent(types.NotificationEvent{Name: "die", Attributes: map[string]string{"exitCode": "1"}}))
}
