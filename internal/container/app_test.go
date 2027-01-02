package container

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAppKey(t *testing.T) {
	data, err := os.ReadFile("app_key_cases.json")
	require.NoError(t, err)
	var cases []struct {
		Why, Key  string
		Container Container
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	require.NotEmpty(t, cases)
	for _, tt := range cases {
		t.Run(tt.Why, func(t *testing.T) { assert.Equal(t, tt.Key, AppKey(tt.Container)) })
	}
}

func TestAppIndex_survives_a_restart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "app-links.json")
	index := OpenAppIndex(path)
	index.Remember([]Container{{ID: "old", Name: "redis", Host: "h1"}})
	require.NoError(t, index.Save())

	app, ok := OpenAppIndex(path).Find("old")
	assert.True(t, ok)
	assert.Equal(t, "h1/redis", app)
}

func TestAppIndex_drops_the_oldest_past_its_limit(t *testing.T) {
	index := OpenAppIndex("")
	index.limit = 2
	for i := range 3 {
		index.Remember([]Container{{ID: fmt.Sprint(i), Name: "redis", Host: "h1"}})
	}
	_, ok := index.Find("0")
	assert.False(t, ok)
	_, ok = index.Find("2")
	assert.True(t, ok)
	assert.Len(t, index.apps, 2)
}

func TestOpenAppIndex_starts_empty_on_a_broken_file(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app-links.json")
	require.NoError(t, os.WriteFile(path, []byte("{oops"), 0o600))
	index := OpenAppIndex(path)
	index.Remember([]Container{{ID: "new", Name: "redis", Host: "h1"}})
	require.NoError(t, index.Save())
	_, ok := OpenAppIndex(path).Find("new")
	assert.True(t, ok)
}

func TestAppIndex_retries_a_failed_save(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "data")
	require.NoError(t, os.WriteFile(blocked, nil, 0o600))
	path := filepath.Join(blocked, "app-links.json")
	index := OpenAppIndex(path)
	index.Remember([]Container{{ID: "old", Name: "redis", Host: "h1"}})
	require.Error(t, index.Save())

	require.NoError(t, os.Remove(blocked))
	require.NoError(t, index.Save())
	_, ok := OpenAppIndex(path).Find("old")
	assert.True(t, ok)
}
