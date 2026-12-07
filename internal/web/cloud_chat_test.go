package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/cloud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The exact shape useViewContext() produces and cloudChat.ts posts. visibleAt
// is an ISO string because that is what the browser has; sending it as one used
// to fail the decode and answer 400 for every turn.
const realChatBody = `{"message":"why is this crashing","view":{` +
	`"kind":"container","target":"dev123",` +
	`"containers":[{"id":"dev123","name":"dev","host":"localhost"}],` +
	`"hosts":["localhost"],"search":"connection refused","levels":["warn","error"],` +
	`"visibleAt":"2026-09-09T14:02:44.123Z","historical":false}}`

func chatHandler(t *testing.T, chat func(context.Context, string, cloud.ViewContext, string, bool, cloud.Principal, func(cloud.ChatEvent)) error) *handler {
	t.Helper()
	// userRef writes a secret next to the other data files; keep it in a temp
	// dir rather than the repo.
	t.Chdir(t.TempDir())
	userRefOnce = sync.Once{}
	userRefSecret = nil

	h := restrictedHandler(t)
	h.config.Cloud = CloudHooks{Chat: chat}
	return h
}

func postChat(h *handler, body string, user auth.User) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/cloud/chat", strings.NewReader(body))
	req = req.WithContext(auth.WithUser(req.Context(), user))
	rr := httptest.NewRecorder()
	h.cloudChat(rr, req)
	return rr
}

func Test_cloudChat_acceptsWhatTheBrowserSends(t *testing.T) {
	var got cloud.ViewContext
	h := chatHandler(t, func(_ context.Context, message string, view cloud.ViewContext, _ string, _ bool, _ cloud.Principal, emit func(cloud.ChatEvent)) error {
		got = view
		emit(cloud.ChatEvent{Kind: "delta", Text: "postgres restarted"})
		emit(cloud.ChatEvent{Kind: "done"})
		return nil
	})

	rr := postChat(h, realChatBody, auth.User{Username: "amir", Roles: auth.All})

	require.Equal(t, http.StatusOK, rr.Code)
	assert.Contains(t, rr.Header().Get("Content-Type"), "text/event-stream")
	assert.Contains(t, rr.Body.String(), `"kind":"delta"`)
	assert.Contains(t, rr.Body.String(), "postgres restarted")
	assert.Equal(t, "2026-09-09T14:02:44.123Z", got.VisibleAt)
	assert.Equal(t, "connection refused", got.Search)
	assert.Equal(t, []string{"warn", "error"}, got.Levels)
}

// Clear in the pane has to reach cloud, which keeps the thread too.
func Test_cloudChat_passesNewThread(t *testing.T) {
	var got []bool
	h := chatHandler(t, func(_ context.Context, _ string, _ cloud.ViewContext, _ string, newThread bool, _ cloud.Principal, _ func(cloud.ChatEvent)) error {
		got = append(got, newThread)
		return nil
	})

	postChat(h, `{"message":"hi","view":{"kind":"index"},"newThread":true}`, auth.User{Username: "amir", Roles: auth.All})
	postChat(h, `{"message":"hi","view":{"kind":"index"}}`, auth.User{Username: "amir", Roles: auth.All})
	assert.Equal(t, []bool{true, false}, got)
}

func Test_cloudChat_rejectsAnEmptyMessage(t *testing.T) {
	h := chatHandler(t, func(context.Context, string, cloud.ViewContext, string, bool, cloud.Principal, func(cloud.ChatEvent)) error {
		t.Fatal("cloud should not be called for an empty message")
		return nil
	})

	rr := postChat(h, `{"message":"","view":{"kind":"index"}}`, auth.User{Username: "amir", Roles: auth.All})
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

// The turn runs as the person who asked. This is the whole point of opening the
// stream inside the request rather than reusing the shared ToolStream.
func Test_cloudChat_runsAsTheAskingUser(t *testing.T) {
	var got cloud.Principal
	h := chatHandler(t, func(_ context.Context, _ string, _ cloud.ViewContext, _ string, _ bool, p cloud.Principal, _ func(cloud.ChatEvent)) error {
		got = p
		return nil
	})

	postChat(h, realChatBody, auth.User{Username: "amir", Roles: auth.Download, ContainerLabels: devLabels})

	assert.Equal(t, cloud.PrincipalUser, got.Kind)
	assert.Equal(t, devLabels, got.Labels)
	assert.Equal(t, auth.Download, got.Roles)
	assert.Nil(t, got.ActionLabels)

	// The assistant's actions stay inside the user's action_filters.
	postChat(h, realChatBody, auth.User{Username: "amir", Roles: auth.All, ContainerLabels: filterAB, ActionLabels: actionsA})
	assert.Equal(t, actionsA, got.ActionLabels)
}

// A filtered user must not be able to put a container they cannot see into the
// context and have the assistant discuss it.
func Test_cloudChat_scopesTheClaimedView(t *testing.T) {
	var got cloud.ViewContext
	h := chatHandler(t, func(_ context.Context, _ string, view cloud.ViewContext, _ string, _ bool, _ cloud.Principal, _ func(cloud.ChatEvent)) error {
		got = view
		return nil
	})

	body := `{"message":"what is wrong","view":{"kind":"index","containers":[` +
		`{"id":"dev123","name":"dev","host":"localhost"},` +
		`{"id":"prod456","name":"prod","host":"localhost"}]}}`
	postChat(h, body, auth.User{Username: "amir", Roles: auth.All, ContainerLabels: devLabels})

	require.Len(t, got.Containers, 1)
	assert.Equal(t, "dev123", got.Containers[0].ID)
}

// Cloud partitions threads by this, so it has to be stable and it must never be
// the username.
func Test_cloudChat_sendsAnOpaqueUserRef(t *testing.T) {
	var refs []string
	h := chatHandler(t, func(_ context.Context, _ string, _ cloud.ViewContext, ref string, _ bool, _ cloud.Principal, _ func(cloud.ChatEvent)) error {
		refs = append(refs, ref)
		return nil
	})

	postChat(h, realChatBody, auth.User{Username: "amir", Roles: auth.All})
	postChat(h, realChatBody, auth.User{Username: "amir", Roles: auth.All})
	postChat(h, realChatBody, auth.User{Username: "someone-else", Roles: auth.All})

	require.Len(t, refs, 3)
	assert.NotEmpty(t, refs[0])
	assert.NotContains(t, refs[0], "amir")
	assert.Equal(t, refs[0], refs[1])
	assert.NotEqual(t, refs[0], refs[2])
}

// Cloud draws a turn's pictures from instance-wide history, so a filtered user
// gets the answer without them: a ranking or a run of log lines could name a
// container outside the filter. Everyone else still gets them.
func Test_cloudChat_dropsPicturesForAFilteredUser(t *testing.T) {
	h := chatHandler(t, func(_ context.Context, _ string, _ cloud.ViewContext, _ string, _ bool, _ cloud.Principal, emit func(cloud.ChatEvent)) error {
		emit(cloud.ChatEvent{Kind: "done", Text: "prod uses the most memory", Visuals: []cloud.ChatVisual{
			{Type: "container_ranking", Rows: []cloud.ChatVisualRankRow{{Container: "prod", Value: 900}}},
		}})
		return nil
	})

	filtered := postChat(h, realChatBody, auth.User{Username: "amir", Roles: auth.All, ContainerLabels: devLabels})
	assert.Contains(t, filtered.Body.String(), "prod uses the most memory")
	assert.NotContains(t, filtered.Body.String(), "container_ranking")

	everyone := postChat(h, realChatBody, auth.User{Username: "admin", Roles: auth.All})
	assert.Contains(t, everyone.Body.String(), "container_ranking")
}
