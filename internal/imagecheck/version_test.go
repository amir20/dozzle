package imagecheck

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRegistry serves JSON documents by the last path segment (a digest).
func fakeRegistry(docs map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		segments := strings.Split(r.URL.Path, "/")
		doc, ok := docs[segments[len(segments)-1]]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(doc)
	}
}

func platform(os, arch string) map[string]string {
	return map[string]string{"os": os, "architecture": arch}
}

// Official Docker Hub images annotate each platform in the index, so a
// single request answers.
func TestVersionFromIndexAnnotation(t *testing.T) {
	checker, calls, host := newTestChecker(t, time.Minute, fakeRegistry(map[string]any{
		"sha256:index": map[string]any{
			"mediaType": "application/vnd.oci.image.index.v1+json",
			"manifests": []any{
				map[string]any{
					"digest":      "sha256:attestation",
					"platform":    platform("unknown", "unknown"),
					"annotations": map[string]string{VersionLabel: "wrong"},
				},
				map[string]any{
					"digest":      "sha256:amd64",
					"platform":    platform("linux", "amd64"),
					"annotations": map[string]string{VersionLabel: "18.6-alpine3.24"},
				},
			},
		},
	}))

	version, _, err := checker.version(context.Background(), host+"/postgres:18-alpine", "sha256:index")

	require.NoError(t, err)
	assert.Equal(t, "18.6-alpine3.24", version)
	assert.Equal(t, int32(1), calls.Load())
}

// Without annotations the version comes from the image config's labels,
// through the platform manifest.
func TestVersionFromConfigLabel(t *testing.T) {
	checker, calls, host := newTestChecker(t, time.Minute, fakeRegistry(map[string]any{
		"sha256:index": map[string]any{
			"mediaType": "application/vnd.oci.image.index.v1+json",
			"manifests": []any{map[string]any{"digest": "sha256:image", "platform": platform("linux", "arm64")}},
		},
		"sha256:image": map[string]any{
			"mediaType": "application/vnd.oci.image.manifest.v1+json",
			"config":    map[string]string{"digest": "sha256:config"},
		},
		"sha256:config": map[string]any{
			"config": map[string]any{"Labels": map[string]string{VersionLabel: "12.3.8"}},
		},
	}))

	version, _, err := checker.version(context.Background(), host+"/app:latest", "sha256:index")

	require.NoError(t, err)
	assert.Equal(t, "12.3.8", version)
	assert.Equal(t, int32(2), calls.Load())
}

// A digest never changes, so an image without a version is not asked again.
func TestVersionMissingIsCached(t *testing.T) {
	checker, calls, host := newTestChecker(t, time.Minute, fakeRegistry(map[string]any{
		"sha256:image": map[string]any{
			"mediaType": "application/vnd.oci.image.manifest.v1+json",
			"config":    map[string]string{"digest": "sha256:config"},
		},
		"sha256:config": map[string]any{"config": map[string]any{}},
	}))

	for range 2 {
		version, _, err := checker.version(context.Background(), host+"/app:latest", "sha256:image")
		require.NoError(t, err)
		assert.Empty(t, version)
	}
	assert.Equal(t, int32(1), calls.Load())
}

// A failure is kept for a while, so a refusing registry is not asked on
// every check.
func TestVersionErrorIsCachedBriefly(t *testing.T) {
	checker, calls, host := newTestChecker(t, time.Minute, fakeRegistry(map[string]any{}))

	for range 2 {
		_, _, err := checker.version(context.Background(), host+"/app:latest", "sha256:gone")
		assert.ErrorIs(t, err, ErrNotFound)
	}
	assert.Equal(t, int32(1), calls.Load())
}

// Versions are read with GETs, never the HEAD the update check uses.
func TestVersionUsesGet(t *testing.T) {
	var methods []string
	checker, _, host := newTestChecker(t, time.Minute, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		_ = json.NewEncoder(w).Encode(map[string]any{"annotations": map[string]string{VersionLabel: "1.0"}})
	})

	version, _, err := checker.version(context.Background(), host+"/app:latest", "sha256:image")

	require.NoError(t, err)
	assert.Equal(t, "1.0", version)
	assert.Equal(t, []string{http.MethodGet}, methods)
}

// withVersionsRegistry answers the update check's HEAD with sha256:new and
// serves a version for both digests. remaining, when set, is the pull
// allowance Docker Hub style registries report.
func withVersionsRegistry(remaining string) http.HandlerFunc {
	versions := fakeRegistry(map[string]any{
		"sha256:old": map[string]any{"annotations": map[string]string{VersionLabel: "1.0"}},
		"sha256:new": map[string]any{"annotations": map[string]string{VersionLabel: "1.1"}},
	})
	return func(w http.ResponseWriter, r *http.Request) {
		if remaining != "" {
			w.Header().Set("RateLimit-Remaining", remaining)
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Docker-Content-Digest", "sha256:new")
			return
		}
		versions(w, r)
	}
}

func TestWithVersionsFillsBothSides(t *testing.T) {
	checker, _, host := newTestChecker(t, time.Minute, withVersionsRegistry(""))
	result := checker.Check(context.Background(), host+"/app:latest", []string{host + "/app@sha256:old"}, false)

	result = checker.WithVersions(context.Background(), result, nil)

	assert.Equal(t, "1.0", result.CurrentVersion)
	assert.Equal(t, "1.1", result.LatestVersion)
}

// The running version comes from the container's labels when the latest came
// from labels too, which saves a request.
func TestWithVersionsPrefersLabel(t *testing.T) {
	versions := fakeRegistry(map[string]any{
		"sha256:new":    map[string]any{"mediaType": "application/vnd.oci.image.manifest.v1+json", "config": map[string]string{"digest": "sha256:config"}},
		"sha256:config": map[string]any{"config": map[string]any{"Labels": map[string]string{VersionLabel: "1.1"}}},
	})
	checker, calls, host := newTestChecker(t, time.Minute, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Docker-Content-Digest", "sha256:new")
			return
		}
		versions(w, r)
	})
	result := checker.Check(context.Background(), host+"/app:latest", []string{host + "/app@sha256:old"}, false)

	result = checker.WithVersions(context.Background(), result, map[string]string{VersionLabel: "1.0-label"})

	assert.Equal(t, "1.0-label", result.CurrentVersion)
	assert.Equal(t, "1.1", result.LatestVersion)
	assert.Equal(t, int32(2), calls.Load(), "one HEAD for the check, one manifest GET for the latest, none for the current")
}

// An annotated latest is not compared with a label, which may be the base
// image's.
func TestWithVersionsIgnoresLabelForAnnotatedLatest(t *testing.T) {
	checker, _, host := newTestChecker(t, time.Minute, withVersionsRegistry(""))
	result := checker.Check(context.Background(), host+"/app:latest", []string{host + "/app@sha256:old"}, false)

	result = checker.WithVersions(context.Background(), result, map[string]string{VersionLabel: "24.04"})

	assert.Equal(t, "1.0", result.CurrentVersion)
	assert.Equal(t, "1.1", result.LatestVersion)
}

// One caller giving up does not fail, or poison, the lookup for the others.
func TestVersionIgnoresCallerCancel(t *testing.T) {
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	registry := withVersionsRegistry("")
	checker, _, host := newTestChecker(t, time.Minute, func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-release
		registry(w, r)
	})

	ctx, cancel := context.WithCancel(context.Background())
	left := make(chan error, 1)
	go func() {
		_, _, err := checker.version(ctx, host+"/app:latest", "sha256:new")
		left <- err
	}()
	<-arrived
	cancel()
	select {
	case err := <-left:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Error("the cancelled caller was still waiting for the registry")
	}
	close(release)

	version, _, err := checker.version(context.Background(), host+"/app:latest", "sha256:new")
	require.NoError(t, err)
	assert.Equal(t, "1.1", version)
}

// Versions cost pulls, so nothing is fetched unless an update is waiting.
func TestWithVersionsOnlyForUpdates(t *testing.T) {
	checker, calls, host := newTestChecker(t, time.Minute, withVersionsRegistry(""))
	result := checker.Check(context.Background(), host+"/app:latest", []string{host + "/app@sha256:new"}, false)

	result = checker.WithVersions(context.Background(), result, nil)

	assert.Equal(t, StatusUpToDate, result.Status)
	assert.Empty(t, result.LatestVersion)
	assert.Equal(t, int32(1), calls.Load())
}

// A registry close to its pull limit keeps its pulls for the update itself,
// and the version is read once the allowance is back.
func TestWithVersionsSkipsWhenQuotaIsLow(t *testing.T) {
	remaining := "5;w=3600"
	checker, calls, host := newTestChecker(t, time.Minute, func(w http.ResponseWriter, r *http.Request) {
		withVersionsRegistry(remaining)(w, r)
	})
	image, local := host+"/app:latest", []string{host + "/app@sha256:old"}

	result := checker.WithVersions(context.Background(), checker.Check(context.Background(), image, local, false), nil)

	assert.Equal(t, StatusUpdateAvailable, result.Status)
	assert.Empty(t, result.LatestVersion)
	assert.Equal(t, int32(1), calls.Load(), "only the HEAD")

	remaining = "80;w=3600"
	result = checker.WithVersions(context.Background(), checker.Check(context.Background(), image, local, true), nil)

	assert.Equal(t, "1.1", result.LatestVersion)
}

// Some images (Collabora, for one) label their release with a plain
// "version" instead of the OCI key.
func TestVersionFromFallbackLabel(t *testing.T) {
	checker, _, host := newTestChecker(t, time.Minute, fakeRegistry(map[string]any{
		"sha256:image": map[string]any{
			"mediaType": "application/vnd.oci.image.manifest.v1+json",
			"config":    map[string]string{"digest": "sha256:config"},
		},
		"sha256:config": map[string]any{
			"config": map[string]any{"Labels": map[string]string{"version": "26.04.5.2"}},
		},
	}))

	version, _, err := checker.version(context.Background(), host+"/app:latest", "sha256:image")

	require.NoError(t, err)
	assert.Equal(t, "26.04.5.2", version)
}

// An update without a version says why, so the UI does not look broken.
func TestWithVersionsReason(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		reason  string
	}{
		{"undeclared", fakeRegistry(map[string]any{"sha256:new": map[string]any{}}), VersionUndeclared},
		{"rate limited", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, VersionRateLimited},
		{"auth", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }, VersionAuth},
		{"failed", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }, VersionFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checker, _, host := newTestChecker(t, time.Minute, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodHead {
					w.Header().Set("Docker-Content-Digest", "sha256:new")
					return
				}
				tt.handler(w, r)
			})
			result := checker.Check(context.Background(), host+"/app:latest", []string{host + "/app@sha256:old"}, false)

			result = checker.WithVersions(context.Background(), result, nil)

			assert.Empty(t, result.LatestVersion)
			assert.Equal(t, tt.reason, result.VersionReason)
		})
	}
}

// A plain "version" on the container may be the user's own compose label, so
// the running version is read from the registry instead.
func TestWithVersionsIgnoresPlainVersionOnContainer(t *testing.T) {
	checker, _, host := newTestChecker(t, time.Minute, withVersionsRegistry(""))
	result := checker.Check(context.Background(), host+"/app:latest", []string{host + "/app@sha256:old"}, false)

	result = checker.WithVersions(context.Background(), result, map[string]string{"version": "compose-label"})

	assert.Equal(t, "1.0", result.CurrentVersion)
}
