package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

const maxImportURL = 2048

type ProductImportService interface {
	QueueImports(ctx context.Context, userID uuid.UUID, input service.QueueImportsInput) ([]service.ItemUpload, error)
}

func (t *tools) registerImports(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "import_item_from_url",
		Annotations: &mcp.ToolAnnotations{
			Title: "Import item from shop link", DestructiveHint: new(false), OpenWorldHint: new(true),
		},
		Description: "Queue a background import of a shop product page, the same as pasting the link into the app. " +
			"Returns the import job; poll get_import with its id. The new item is saved as a draft. Requires write access.",
	}, t.importItemFromURL)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_import", Annotations: readOnly,
		Description: "Get a shop link import's stage and status, why it failed, and the created item once it is done.",
	}, t.getImport)
}

type importItemInput struct {
	URL      string `json:"url" jsonschema:"http(s) product page link, ≤2048 chars"`
	Category string `json:"category,omitempty" jsonschema:"fallback when the page has none: Tops, Bottoms, Shoes, Outerwear, Accessories or Dresses"`
}

type importedItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
}

type importJob struct {
	ID         string        `json:"id"`
	SourceURL  string        `json:"source_url,omitempty"`
	Stage      string        `json:"stage,omitempty" jsonschema:"queued, fetching, reading, saving_photo or done"`
	Status     string        `json:"status" jsonschema:"pending, queued, processing, completed, failed, cancelled, retrying or needs_help"`
	FailReason string        `json:"fail_reason,omitempty" jsonschema:"blocked, not_found, timeout or no_details"`
	Error      string        `json:"error,omitempty"`
	Item       *importedItem `json:"item,omitempty" jsonschema:"the created item once the import is done"`
}

func (t *tools) importItemFromURL(ctx context.Context, _ *mcp.CallToolRequest, in importItemInput) (*mcp.CallToolResult, importJob, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, importJob{}, err
	}
	link := strings.TrimSpace(in.URL)
	if len(link) > maxImportURL {
		return nil, importJob{}, fmt.Errorf("%w: url must be at most %d characters", errInvalidInput, maxImportURL)
	}
	if u, err := url.Parse(link); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, importJob{}, fmt.Errorf("%w: url must be an http or https link", errInvalidInput)
	}
	category, err := optionalCategory(in.Category)
	if err != nil {
		return nil, importJob{}, err
	}
	user := identity.MustGetFromContext(ctx)
	uploads, err := t.productImports.QueueImports(ctx, user.UserID, service.QueueImportsInput{Links: []string{link}, CategoryHint: category})
	if err != nil {
		return nil, importJob{}, t.toolError(ctx, "import_item_from_url", err)
	}
	if len(uploads) == 0 {
		return nil, importJob{}, t.toolError(ctx, "import_item_from_url", fmt.Errorf("failed to queue import: no job returned"))
	}
	return nil, toImportJob(uploads[0]), nil
}

func (t *tools) getImport(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, importJob, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return nil, importJob{}, err
	}
	user := identity.MustGetFromContext(ctx)
	upload, err := t.items.GetItemUpload(ctx, user.UserID, id)
	if err != nil {
		return nil, importJob{}, t.toolError(ctx, "get_import", err)
	}
	if upload.Kind != service.ItemImportLinkJobKind {
		return nil, importJob{}, t.toolError(ctx, "get_import", fmt.Errorf("failed to find import %s: %w", id, service.ErrNotFound))
	}
	return nil, toImportJob(upload), nil
}

func toImportJob(u service.ItemUpload) importJob {
	out := importJob{
		ID: u.ID.String(), SourceURL: u.SourceURL, Stage: string(u.Stage), Status: string(u.Status),
		FailReason: string(u.FailReason), Error: u.ErrorMessage,
	}
	if c := u.CreatedItem; c != nil {
		out.Item = &importedItem{ID: c.ID.String(), Name: c.Name, Category: c.Category}
	}
	return out
}
