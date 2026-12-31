package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func Test_cloudLogVolume(t *testing.T) {
	h := restrictedHandler(t)
	h.hostService = &cloudLinkedService{HostService: h.hostService, cc: &notification.CloudConfig{APIKey: "key"}}
	var asked []string
	var fail error
	h.config.Cloud.GetLogVolume = func(_ context.Context, ids []string) (*cloud.LogVolume, error) {
		asked = ids
		return &cloud.LogVolume{Volume: []cloud.SearchVolumeBucket{{TimestampNs: 5, Level: "error", Count: 2}}, StepNs: 60}, fail
	}
	get := func(ids string, restricted bool) (int, string) {
		asked = nil
		r := httptest.NewRequest(http.MethodGet, "/api/cloud/logs/volume?ids="+ids, nil)
		if restricted {
			r = asRestrictedUser(r)
		}
		rr := httptest.NewRecorder()
		h.cloudLogVolume(rr, r)
		return rr.Code, rr.Body.String()
	}

	code, body := get("prod456,gone1", false)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{"prod456", "gone1"}, asked)
	assert.Contains(t, body, `{"ts":5,"level":"error","count":2}`)

	// A filtered user never has a container counted that they cannot see, a removed one included.
	get("dev123,prod456,gone1", true)
	assert.Equal(t, []string{"dev123"}, asked)
	code, body = get("prod456,gone1", true)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"volume":[]`)
	assert.Nil(t, asked)

	code, _ = get(strings.Repeat("a,", 201), false)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Nil(t, asked)

	// An older Cloud is no error: the strip then counts what is here.
	fail = fmt.Errorf("cloud: %w", status.Error(codes.Unimplemented, ""))
	code, body = get("prod456", false)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"volume":[]`)
	fail = status.Error(codes.Unavailable, "")
	code, _ = get("prod456", false)
	assert.Equal(t, http.StatusBadGateway, code)
}
