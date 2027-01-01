package imagecheck

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tagRegistry lists all, oldest first, two a page, the way ghcr.io does: from the
// tag after last, or nothing when it has no such tag.
func tagRegistry(t *testing.T, all []string) (image string, requests *int) {
	t.Helper()
	requests = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		assert.Equal(t, "/v2/team/app/tags/list", r.URL.Path)
		rest := all
		if last := r.URL.Query().Get("last"); last != "" {
			i := slices.Index(all, last)
			if i < 0 {
				i = len(all) - 1
			}
			rest = all[i+1:]
		}
		page := rest[:min(2, len(rest))]
		if len(rest) > 2 {
			// Another host in the link is ignored: the login would go with it.
			w.Header().Set("Link", fmt.Sprintf(`<https://elsewhere.invalid/v2/team/app/tags/list?last=%s&n=1000>; rel="next"`, page[1]))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tags": page})
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://") + "/team/app", requests
}

func manyTags(n int) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = fmt.Sprintf("1.%d", i)
	}
	return tags
}

func tagChecker() *Checker { return NewChecker(NewRegistry(time.Second), time.Hour) }

func TestTagsListsEveryTagOnce(t *testing.T) {
	all := manyTags(7)
	image, _ := tagRegistry(t, all)
	for _, current := range []string{"1.0", "1.3", "1.6", "9.9", "latest"} {
		list, err := tagChecker().Tags(t.Context(), image+":"+current, nil)
		require.NoError(t, err)
		assert.ElementsMatch(t, all, list.Tags, current)
		assert.True(t, list.Complete, current)
	}
}

// A repository too long to read still offers what is newer than the container.
func TestTagsOfALongRepositoryStartAtTheCurrentOne(t *testing.T) {
	image, requests := tagRegistry(t, manyTags(100))
	for tag, labels := range map[string]map[string]string{"1.96": nil, "latest": {VersionLabel: "1.96"}} {
		*requests = 0
		list, err := tagChecker().Tags(t.Context(), image+":"+tag, labels)
		require.NoError(t, err)
		assert.Subset(t, list.Tags, []string{"1.97", "1.98", "1.99"})
		assert.False(t, list.Complete, "the middle was never read")
		assert.LessOrEqual(t, *requests, 2*maxTagPages)
	}
}

// Docker Hub reports another limit on listings than on pulls.
func TestTagsLeavePullAllowanceAlone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("RateLimit-Remaining", "1499;w=60")
		fmt.Fprint(w, `{"tags":["1"]}`)
	}))
	defer srv.Close()
	checker := tagChecker()
	_, err := checker.Tags(t.Context(), strings.TrimPrefix(srv.URL, "http://")+"/app:1", nil)
	require.NoError(t, err)
	assert.Empty(t, checker.registry.quotas)
}

func TestTagsReportsARefusal(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := tagChecker().Tags(t.Context(), strings.TrimPrefix(srv.URL, "http://")+"/app:1", nil)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestRankTags(t *testing.T) {
	tags := []string{"1.9", "latest", "1.10", "1.9-alpine", "1.28-alpine", "stable", "1.10-alpine", "1.10.0", "1.10.11", "1.10.2"}
	assert.Equal(t, []string{"1.28-alpine", "1.10-alpine", "1.9-alpine", "stable", "latest", "1.10.11", "1.10.2", "1.10.0", "1.10", "1.9"}, rankTags(tags, "1.9-alpine"))
	assert.Equal(t, []string{"1.10.11", "1.10.2", "1.10.0", "1.10", "1.9", "stable", "latest", "1.28-alpine", "1.10-alpine", "1.9-alpine"}, rankTags(tags, "latest"))
}

func TestRankTagsKeepsDatesApart(t *testing.T) {
	tags := []string{"20240329", "3.21", "20250108", "3.22.1", "edge"}
	versionsFirst := []string{"3.22.1", "3.21", "20250108", "20240329", "edge"}
	assert.Equal(t, versionsFirst, rankTags(tags, "3.21"))
	assert.Equal(t, versionsFirst, rankTags(tags, "latest"))
	assert.Equal(t, []string{"20250108", "20240329", "3.22.1", "3.21", "edge"}, rankTags(tags, "20240329"))
	assert.Equal(t, []string{"3.21-slim", "3.22", "20250108"}, rankTags([]string{"20250108", "3.22", "3.21-slim"}, "3.20-slim"))
}

func TestTagsAreRanked(t *testing.T) {
	image, _ := tagRegistry(t, []string{"1.9", "1.10", "1.2", "edge"})
	list, err := tagChecker().Tags(t.Context(), image+":latest", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"1.10", "1.9", "1.2", "edge"}, list.Tags)
}

func TestNextPage(t *testing.T) {
	cases := []struct {
		name string
		link string
		want string
	}{
		{
			name: "single next link",
			link: `<https://elsewhere.invalid/v2/team/app/tags/list?last=1.1&n=1000>; rel="next"`,
			want: "/v2/team/app/tags/list?last=1.1&n=1000",
		},
		{
			name: "prev before next",
			link: `</v2/team/app/tags/list?last=1.0&n=1000>; rel="prev", </v2/team/app/tags/list?last=1.2&n=1000>; rel="next"`,
			want: "/v2/team/app/tags/list?last=1.2&n=1000",
		},
		{
			name: "next substring in non-next link",
			link: `</v2/team/app/tags/list?last=1.0>; rel="prev", </v2/next/tags/list>; rel="last"`,
			want: "",
		},
		{
			name: "rel value containing next as substring",
			link: `</v2/team/app/tags/list?last=1.0>; rel="notnext"`,
			want: "",
		},
		{
			name: "unquoted next rel",
			link: `</v2/team/app/tags/list?last=1.2>; rel=next`,
			want: "/v2/team/app/tags/list?last=1.2",
		},
		{
			name: "non-v2 path rejected",
			link: `</v2/team/app/tags/list?last=1.0>; rel="prev", </api/tags>; rel="next"`,
			want: "",
		},
		{
			name: "comma in query and quoted param",
			link: `</v2/team/app/tags/list?last=a,b>; title="x, y"; rel="next"`,
			want: "/v2/team/app/tags/list?last=a,b",
		},
		{
			name: "multiple rel tokens",
			link: `</v2/team/app/tags/list?last=1.2>; rel="prefetch next"`,
			want: "/v2/team/app/tags/list?last=1.2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, nextPage(tc.link))
		})
	}
}

func TestTagsFollowsNextWhenPrevComesFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("page") {
		case "":
			w.Header().Add("Link", `</v2/team/app/tags/list?page=2>; rel="next"`)
			fmt.Fprint(w, `{"tags":["1.0"]}`)
		case "2":
			w.Header().Add("Link", `</v2/team/app/tags/list?page=1>; rel="prev"`)
			w.Header().Add("Link", `</v2/team/app/tags/list?page=3>; rel="next"`)
			fmt.Fprint(w, `{"tags":["1.1"]}`)
		case "3":
			w.Header().Set("Link", `</v2/team/app/tags/list?page=2>; rel="prev"`)
			fmt.Fprint(w, `{"tags":["1.2"]}`)
		default:
			t.Errorf("unexpected page %q", r.URL.Query().Get("page"))
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	image := strings.TrimPrefix(srv.URL, "http://") + "/team/app:1.0"
	list, err := tagChecker().Tags(t.Context(), image, nil)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"1.0", "1.1", "1.2"}, list.Tags)
	assert.True(t, list.Complete)
}
