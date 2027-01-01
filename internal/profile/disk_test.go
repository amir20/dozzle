package profile

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsRoundTrip(t *testing.T) {
	in := `{"showAppIcons":false,"showImageUpdateAlert":true,"terminalFontSize":16,"hiddenColumns":[],"movingAverage":false,"showLogVolume":false,"foldRepeats":false,"lineStyle":"plain"}`

	var s Settings
	require.NoError(t, json.Unmarshal([]byte(in), &s))

	out, err := json.Marshal(s)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	assert.Equal(t, false, got["showAppIcons"])
	assert.Equal(t, true, got["showImageUpdateAlert"])
	assert.Equal(t, float64(16), got["terminalFontSize"])
	// an empty list is a choice (show everything), not an absent setting
	assert.Equal(t, []any{}, got["hiddenColumns"])
	assert.Equal(t, false, got["movingAverage"])
	assert.Equal(t, false, got["showLogVolume"])
	assert.Equal(t, false, got["foldRepeats"])
	assert.Equal(t, "plain", got["lineStyle"])
}

func TestSettingsOmitsUnsetFields(t *testing.T) {
	out, err := json.Marshal(Settings{})
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	assert.NotContains(t, got, "showAppIcons")
	assert.NotContains(t, got, "showImageUpdateAlert")
	assert.NotContains(t, got, "terminalFontSize")
	assert.NotContains(t, got, "hiddenColumns")
	assert.NotContains(t, got, "movingAverage")
	assert.NotContains(t, got, "showLogVolume")
	assert.NotContains(t, got, "foldRepeats")
	assert.NotContains(t, got, "lineStyle")
}

func TestUpdateKeepsCollapsedHostGroups(t *testing.T) {
	old := dataPath
	dataPath = t.TempDir()
	t.Cleanup(func() { dataPath = old })

	require.NoError(t, UpdateFromReader("alice", strings.NewReader(`{"collapsedHostGroups":["Testing"],"savedAt":{"collapsedHostGroups":5}}`)))
	// A later PATCH of another key must not wipe it.
	require.NoError(t, UpdateFromReader("alice", strings.NewReader(`{"releaseSeen":"v1","savedAt":{"releaseSeen":6}}`)))

	got, err := Load("alice")
	require.NoError(t, err)
	assert.Equal(t, []string{"Testing"}, got.CollapsedHostGroups)
	assert.Equal(t, map[string]int64{"collapsedHostGroups": 5, "releaseSeen": 6}, got.SavedAt)

	invented := map[string]map[string]int64{"savedAt": {}}
	for i := range maxSavedAt + 1 {
		invented["savedAt"][strconv.Itoa(i)] = 1
	}
	body, err := json.Marshal(invented)
	require.NoError(t, err)
	require.Error(t, UpdateFromReader("alice", bytes.NewReader(body)))
}

// A client that never finishes its body must not hold up another user's save.
func TestSlowUpdateDoesNotBlockOthers(t *testing.T) {
	old := dataPath
	dataPath = t.TempDir()
	t.Cleanup(func() { dataPath = old })

	slow, w := io.Pipe()
	stuck := make(chan error, 1)
	go func() { stuck <- UpdateFromReader("mallory", slow) }()
	_, err := w.Write([]byte("{")) // returns once the slow update is reading
	require.NoError(t, err)

	saved := make(chan error, 1)
	go func() { saved <- UpdateFromReader("alice", strings.NewReader(`{"releaseSeen":"v1"}`)) }()
	select {
	case err := <-saved:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Error("blocked by another user's upload")
	}
	w.Close()
	require.Error(t, <-stuck)
}
