package components_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitAppHead(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, components.AppHead().Render(t.Context(), &buf))
	html := buf.String()

	for _, want := range []string{
		`<meta name="description" content="Your digital wardrobe: track clothes, plan outfits, wear more of what you own.">`,
		`<link rel="manifest" href="/static/manifest.webmanifest">`,
		`<link rel="apple-touch-icon" href="/static/apple-touch-icon.png">`,
		`content="#FF9A4D" media="(prefers-color-scheme: light)"`,
		`content="#221726" media="(prefers-color-scheme: dark)"`,
		`<link rel="icon" type="image/svg+xml" href="/static/favicon.svg">`,
	} {
		assert.Contains(t, html, want)
	}

	for _, href := range []string{"/static/manifest.webmanifest", "/static/apple-touch-icon.png", "/static/favicon.svg", "/static/favicon-32x32.png"} {
		_, err := os.Stat(staticPath(t, href))
		assert.NoError(t, err, href)
	}
}

func TestUnitManifest(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(staticPath(t, "/static/manifest.webmanifest"))
	require.NoError(t, err)

	var manifest struct {
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		StartURL        string `json:"start_url"`
		Display         string `json:"display"`
		BackgroundColor string `json:"background_color"`
		ThemeColor      string `json:"theme_color"`
		Icons           []struct {
			Src     string `json:"src"`
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))

	assert.Equal(t, "Go Threads", manifest.Name)
	assert.Equal(t, "Threads", manifest.ShortName)
	assert.Equal(t, "/", manifest.StartURL)
	assert.Equal(t, "standalone", manifest.Display)
	assert.Equal(t, "#FFF4EC", manifest.BackgroundColor)
	assert.Equal(t, "#FF9A4D", manifest.ThemeColor)

	purposes := map[string]bool{}
	for _, icon := range manifest.Icons {
		t.Run(icon.Src, func(t *testing.T) {
			f, err := os.Open(staticPath(t, icon.Src))
			require.NoError(t, err)
			defer func() { _ = f.Close() }()

			cfg, err := png.DecodeConfig(f)
			require.NoError(t, err)
			assert.Equal(t, "image/png", icon.Type)
			assert.Equal(t, icon.Sizes, fmt.Sprintf("%dx%d", cfg.Width, cfg.Height))
		})
		purposes[icon.Sizes+" "+icon.Purpose] = true
	}
	assert.True(t, purposes["192x192 any"], "installable needs a 192 icon")
	assert.True(t, purposes["512x512 any"], "installable needs a 512 icon")
	assert.True(t, purposes["512x512 maskable"], "android adaptive icon")
}

func TestUnitManifestShortcuts(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(staticPath(t, "/static/manifest.webmanifest"))
	require.NoError(t, err)

	var manifest struct {
		Shortcuts []struct {
			Name      string `json:"name"`
			ShortName string `json:"short_name"`
			URL       string `json:"url"`
			Icons     []struct {
				Src   string `json:"src"`
				Sizes string `json:"sizes"`
				Type  string `json:"type"`
			} `json:"icons"`
		} `json:"shortcuts"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))

	got := map[string]string{}
	for _, s := range manifest.Shortcuts {
		got[s.Name] = s.URL
		assert.NotEmpty(t, s.ShortName, s.Name)
		require.NotEmpty(t, s.Icons, s.Name)
		for _, icon := range s.Icons {
			f, err := os.Open(staticPath(t, icon.Src))
			require.NoError(t, err, icon.Src)
			cfg, err := png.DecodeConfig(f)
			_ = f.Close()
			require.NoError(t, err, icon.Src)
			assert.Equal(t, "image/png", icon.Type)
			assert.Equal(t, icon.Sizes, fmt.Sprintf("%dx%d", cfg.Width, cfg.Height))
		}
	}
	assert.Equal(t, map[string]string{
		"Log today's outfit": "/quick",
		"Add an item":        "/items/new",
		"Calendar":           "/calendar",
	}, got)
}

func TestUnitManifestShareTarget(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(staticPath(t, "/static/manifest.webmanifest"))
	require.NoError(t, err)

	var manifest struct {
		ShareTarget struct {
			Action  string `json:"action"`
			Method  string `json:"method"`
			Enctype string `json:"enctype"`
			Params  struct {
				Title string `json:"title"`
				Text  string `json:"text"`
				URL   string `json:"url"`
				Files []struct {
					Name   string   `json:"name"`
					Accept []string `json:"accept"`
				} `json:"files"`
			} `json:"params"`
		} `json:"share_target"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))

	share := manifest.ShareTarget
	assert.Equal(t, "/share-target", share.Action)
	assert.Equal(t, "POST", share.Method)
	assert.Equal(t, "multipart/form-data", share.Enctype)
	assert.Equal(t, "title", share.Params.Title)
	assert.Equal(t, "text", share.Params.Text)
	assert.Equal(t, "url", share.Params.URL)
	require.Len(t, share.Params.Files, 1)
	assert.Equal(t, "files", share.Params.Files[0].Name)
	for _, accept := range []string{"image/jpeg", "image/png", "image/webp", "image/avif"} {
		assert.Contains(t, share.Params.Files[0].Accept, accept)
	}
}

func staticPath(t *testing.T, href string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..")
	return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(href, "/")))
}
