package mcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitMCPImports(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	link := "https://shop.example.com/oxford-shirt"

	tests := []struct {
		name      string
		scopes    string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
		wantNot   []string
	}{
		{
			name: "import needs write", tool: "import_item_from_url", args: fmt.Sprintf(`{"url":%q}`, link),
			wantError: "lacks the write scope",
		},
		{
			name: "import queues the link for the token user", scopes: writeScope,
			tool: "import_item_from_url", args: fmt.Sprintf(`{"url":" %s ","category":"tops"}`, link),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().QueueImports(mock.Anything, userID, service.QueueImportsInput{Links: []string{link}, CategoryHint: "Tops"}).
					Return([]service.ItemUpload{{ID: jobID, SourceURL: link, Stage: service.ImportStageQueued, Status: service.ItemUploadStatusQueued}}, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, jobID), `"stage":"queued"`, `"status":"queued"`, fmt.Sprintf(`"source_url":%q`, link)},
		},
		{
			name: "import reports a queue failure", scopes: writeScope,
			tool: "import_item_from_url", args: fmt.Sprintf(`{"url":%q}`, link),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().QueueImports(mock.Anything, userID, service.QueueImportsInput{Links: []string{link}}).
					Return([]service.ItemUpload{{ID: jobID, SourceURL: link, Status: service.ItemUploadStatusFailed, ErrorMessage: "Couldn't start that import"}}, nil)
			},
			wantJSON: []string{`"status":"failed"`, `"error":"Couldn't start that import"`},
		},
		{
			name: "import rejects a non-http url", scopes: writeScope,
			tool: "import_item_from_url", args: `{"url":"ftp://shop.example.com/shirt"}`,
			wantError: "url must be an http or https link",
		},
		{
			name: "import rejects an empty url", scopes: writeScope,
			tool: "import_item_from_url", args: `{"url":""}`,
			wantError: "url must be an http or https link",
		},
		{
			name: "import rejects a long url", scopes: writeScope,
			tool: "import_item_from_url", args: fmt.Sprintf(`{"url":"https://shop.example.com/%s"}`, strings.Repeat("a", 2048)),
			wantError: "url must be at most 2048 characters",
		},
		{
			name: "import rejects an unknown category", scopes: writeScope,
			tool: "import_item_from_url", args: fmt.Sprintf(`{"url":%q,"category":"Knitwear"}`, link),
			wantError: "category must be one of",
		},
		{
			name: "import hides internal errors", scopes: writeScope,
			tool: "import_item_from_url", args: fmt.Sprintf(`{"url":%q}`, link),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().QueueImports(mock.Anything, userID, mock.Anything).Return(nil, assert.AnError)
			},
			wantError: "failed to run import_item_from_url",
		},
		{
			name: "get import in progress", tool: "get_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItemUpload(mock.Anything, userID, jobID).
					Return(service.ItemUpload{ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: link, Stage: service.ImportStageReading, Status: service.ItemUploadStatusProcessing}, nil)
			},
			wantJSON: []string{`"stage":"reading"`, `"status":"processing"`},
			wantNot:  []string{`"item"`},
		},
		{
			name: "get import done returns the created draft item", tool: "get_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItemUpload(mock.Anything, userID, jobID).Return(service.ItemUpload{
					ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: link, Stage: service.ImportStageDone, Status: service.ItemUploadStatusCompleted,
					CreatedItem: &service.ItemUploadCreatedItem{ID: itemID, Name: "Oxford shirt", Category: "Tops"},
				}, nil)
			},
			wantJSON: []string{`"status":"completed"`, fmt.Sprintf(`"item":{"category":"Tops","id":%q,"name":"Oxford shirt"}`, itemID)},
		},
		{
			name: "get import failed with a reason", tool: "get_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItemUpload(mock.Anything, userID, jobID).Return(service.ItemUpload{
					ID: jobID, Kind: service.ItemImportLinkJobKind, SourceURL: link, Stage: service.ImportStageFetching, Status: service.ItemUploadStatusNeedsHelp,
					FailReason: service.ImportFailBlocked, ErrorMessage: "This shop blocks automatic reading.",
				}, nil)
			},
			wantJSON: []string{`"status":"needs_help"`, `"fail_reason":"blocked"`, `"error":"This shop blocks automatic reading."`},
		},
		{
			name: "get import ignores photo uploads", tool: "get_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItemUpload(mock.Anything, userID, jobID).Return(service.ItemUpload{ID: jobID, Kind: service.ItemAnalyzeUploadJobKind}, nil)
			},
			wantError: "not found",
		},
		{
			name: "get import of another user's job", tool: "get_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItemUpload(mock.Anything, userID, jobID).Return(service.ItemUpload{}, fmt.Errorf("failed to get item upload: %w", service.ErrNotFound))
			},
			wantError: "not found",
		},
		{
			name: "get import with a bad id", tool: "get_import", args: `{"id":"nope"}`,
			wantError: "is not a valid id",
		},
		{
			name: "retry needs write", tool: "retry_import", args: fmt.Sprintf(`{"id":%q,"page_html":"<html></html>"}`, jobID),
			wantError: "lacks the write scope",
		},
		{
			name: "retry requeues the import with the pasted page", scopes: writeScope,
			tool: "retry_import", args: fmt.Sprintf(`{"id":%q,"page_html":"<html><h1>Oxford shirt</h1></html>"}`, jobID),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().RetryImport(mock.Anything, userID, service.RetryImportInput{JobID: jobID, PageHTML: "<html><h1>Oxford shirt</h1></html>"}).
					Return(service.ItemUpload{ID: itemID, SourceURL: link, Stage: service.ImportStageQueued, Status: service.ItemUploadStatusQueued}, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, itemID), `"stage":"queued"`, `"status":"queued"`, fmt.Sprintf(`"source_url":%q`, link)},
		},
		{
			name: "retry without a page fetches it again", scopes: writeScope,
			tool: "retry_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().RetryImport(mock.Anything, userID, service.RetryImportInput{JobID: jobID}).
					Return(service.ItemUpload{ID: itemID, Status: service.ItemUploadStatusQueued}, nil)
			},
			wantJSON: []string{`"status":"queued"`},
		},
		{
			name: "retry rejects a page over 2 MiB", scopes: writeScope,
			tool: "retry_import", args: fmt.Sprintf(`{"id":%q,"page_html":%q}`, jobID, strings.Repeat("a", 2<<20+1)),
			wantError: "page_html must be at most 2 MiB",
		},
		{
			name: "retry of an import that isn't blocked or failed", scopes: writeScope,
			tool: "retry_import", args: fmt.Sprintf(`{"id":%q,"page_html":"<html></html>"}`, jobID),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().RetryImport(mock.Anything, userID, mock.Anything).Return(service.ItemUpload{}, service.ErrImportNotRetryable)
			},
			wantError: "import cannot be retried",
		},
		{
			name: "retry of another user's import", scopes: writeScope,
			tool: "retry_import", args: fmt.Sprintf(`{"id":%q,"page_html":"<html></html>"}`, jobID),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().RetryImport(mock.Anything, userID, mock.Anything).
					Return(service.ItemUpload{}, fmt.Errorf("failed to get import job %s: %w", jobID, service.ErrNotFound))
			},
			wantError: "not found",
		},
		{
			name: "retry with a bad id", scopes: writeScope, tool: "retry_import", args: `{"id":"nope"}`,
			wantError: "is not a valid id",
		},
		{
			name: "retry hides internal errors", scopes: writeScope,
			tool: "retry_import", args: fmt.Sprintf(`{"id":%q}`, jobID),
			setup: func(env *testEnv) {
				env.productImports.EXPECT().RetryImport(mock.Anything, userID, mock.Anything).Return(service.ItemUpload{}, assert.AnError)
			},
			wantError: "failed to run retry_import",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(readScope + " " + tt.scopes)})

			result := env.callTool(t, token, tt.tool, tt.args)

			if tt.wantError != "" {
				require.True(t, result.IsError, "expected tool error")
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			for _, want := range tt.wantJSON {
				assert.Contains(t, string(raw), want)
			}
			for _, not := range tt.wantNot {
				assert.NotContains(t, string(raw), not)
			}
		})
	}
}
