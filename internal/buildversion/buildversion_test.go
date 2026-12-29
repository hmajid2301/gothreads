package buildversion_test

import (
	"runtime/debug"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/buildversion"
)

func TestUnitCompute(t *testing.T) {
	t.Parallel()

	base := fstest.MapFS{
		"css/output.css": {Data: []byte("body{}")},
		"vendor/htmx.js": {Data: []byte("htmx")},
	}
	baseVersion, err := buildversion.Compute(base, "")
	require.NoError(t, err)

	tests := []struct {
		name     string
		fsys     fstest.MapFS
		revision string
		same     bool
	}{
		{name: "same files and revision", fsys: base, same: true},
		{name: "changed file", fsys: fstest.MapFS{
			"css/output.css": {Data: []byte("body{color:red}")},
			"vendor/htmx.js": {Data: []byte("htmx")},
		}},
		{name: "renamed file", fsys: fstest.MapFS{
			"css/output2.css": {Data: []byte("body{}")},
			"vendor/htmx.js":  {Data: []byte("htmx")},
		}},
		{name: "added file", fsys: fstest.MapFS{
			"css/output.css": {Data: []byte("body{}")},
			"vendor/htmx.js": {Data: []byte("htmx")},
			"favicon.svg":    {Data: []byte("<svg/>")},
		}},
		{name: "new revision with the same files", fsys: base, revision: "abc123"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := buildversion.Compute(tt.fsys, tt.revision)

			require.NoError(t, err)
			assert.Regexp(t, `^[0-9a-f]{12}$`, got)
			if tt.same {
				assert.Equal(t, baseVersion, got)
			} else {
				assert.NotEqual(t, baseVersion, got)
			}
		})
	}
}

func TestUnitRevision(t *testing.T) {
	t.Parallel()

	vcs := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}}}
	noVCS := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "GOOS", Value: "linux"}}}

	tests := []struct {
		name     string
		info     *debug.BuildInfo
		fallback string
		want     string
	}{
		{name: "vcs revision wins", info: vcs, fallback: "deadbeef", want: "abc123"},
		{name: "falls back to the linked commit", info: noVCS, fallback: "deadbeef", want: "deadbeef"},
		{name: "no build info", fallback: "deadbeef", want: "deadbeef"},
		{name: "ignores an unknown commit", info: noVCS, fallback: "unknown", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, buildversion.Revision(tt.info, tt.fallback))
		})
	}
}

func TestUnitContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		want    string
	}{
		{name: "no version", want: ""},
		{name: "stored version", version: "abc123def456", want: "abc123def456"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			if tt.version != "" {
				ctx = buildversion.WithContext(ctx, tt.version)
			}

			assert.Equal(t, tt.want, buildversion.FromContext(ctx))
		})
	}
}
