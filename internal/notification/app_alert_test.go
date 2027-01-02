package notification

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The expressions are the ones alertTargetFor in alertForm.ts writes: its test holds it to the same file.
func TestAppAlertsMatchTheAppAndNothingElse(t *testing.T) {
	data, err := os.ReadFile("../container/app_key_cases.json")
	require.NoError(t, err)
	var cases []struct {
		Key, Alert string
		Container  container.Container
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	require.NotEmpty(t, cases)

	for _, rule := range cases {
		s := &Subscription{ContainerExpression: rule.Alert}
		require.NoError(t, s.CompileExpressions())
		for _, other := range cases {
			c := other.Container
			// An update is about to remove this one, so how it ends is no news.
			parked := c.Labels == nil && !strings.HasSuffix(other.Key, "/"+c.Name)
			assert.Equal(t, rule.Key == other.Key && !parked, s.MatchesContainer(FromContainerModel(c, container.Host{ID: c.Host})),
				"%s on %s (%s)", rule.Alert, c.Name, other.Key)
		}
	}
}

// As APP_ALERTS in alertForm.ts.
func TestAppAlertCrash(t *testing.T) {
	s := &Subscription{EventExpression: `name == "oom" || (name == "die" && !(attributes["exitCode"] in ["0", "130", "143", "137"]))`}
	require.NoError(t, s.CompileExpressions())
	for code, want := range map[string]bool{"0": false, "130": false, "143": false, "137": false, "1": true, "139": true} {
		assert.Equal(t, want, s.MatchesEvent(types.NotificationEvent{Name: "die", Attributes: map[string]string{"exitCode": code}}), code)
	}
	assert.True(t, s.MatchesEvent(types.NotificationEvent{Name: "oom"}))
}
