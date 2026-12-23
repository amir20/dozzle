package notification

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// CloudConfig is read without a lock while a peer or a person changes the setting.
func TestSetCloudStreamLogsLeavesTheConfigInUseAlone(t *testing.T) {
	p := &Persister{CloudPath: filepath.Join(t.TempDir(), "cloud.yml"), cloudConfig: &CloudConfig{APIKey: "key"}}
	inUse := p.CloudConfig()

	p.SetCloudStreamLogs(false)

	assert.Nil(t, inUse.StreamLogs)
	assert.False(t, p.CloudConfig().StreamLogsEnabled())
	assert.Equal(t, "key", p.CloudConfig().APIKey)
}
