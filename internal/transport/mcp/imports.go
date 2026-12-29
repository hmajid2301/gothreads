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

const (
	maxImportURL      = 2048
	maxImportPageHTML = 2 << 20
)

type ProductImportService interface {
	QueueImports(ctx context.Context, userID uuid.UUID, input service.QueueImportsInput) ([]service.ItemUpload, error)
	RetryImport(ctx context.Context, userID uuid.UUID, input service.RetryImportInput) (service.ItemUpload, error)
}

func (t *tools) registerImports(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "import_item_from_url",
		Annotations: &mcp.ToolAnnotations{
			Title: "Import item from shop link", DestructiveHint: new(false), OpenWorldHint: new(true),
		},
		Description: "Queue a background import of a shop product page, the same as pasting the link into the app. " +
			"Returns the import job; poll get_import with its id. The new item is saved as a draft. " +
			"If the shop blocks the import (status needs_help), ask the user for the page source and send it with retry_import. Requires write access.",
	}, t.importItemFromURL)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_import", Annotations: readOnly,
		Description: "Get a shop link import's stage and status, why it failed, and the created item once it is done. " +
			"Status needs_help (fail_reason blocked) means the shop blocked automatic reading: ask the user to open the page in a desktop browser, " +
			"view its source (Ctrl+U), copy all of it and give it to you, then send it with retry_import.",
	}, t.getImport)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "retry_import",
		Annotations: &mcp.ToolAnnotations{
			Title: "Retry shop link import", DestructiveHint: new(false), OpenWorldHint: new(true),
		},
		Description: fmt.Sprintf("Retry a shop link import that is needs_help or failed, the same as pasting the page source in the app. "+
			"Send page_html (the product page's full HTML source, at most %d MiB) to read the page from it instead of fetching it; "+
			"without page_html the page is fetched again. Each import can be retried once: the retry is a new import job that replaces the old one. "+
			"Returns the new import job; poll get_import with its id. Requires write access.", maxImportPageHTML>>20),
	}, t.retryImport)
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

type retryImportInput struct {
	ID       string `json:"id" jsonschema:"UUID of the import job from import_item_from_url or get_import"`
	PageHTML string `json:"page_html,omitempty" jsonschema:"the product page's full HTML source, at most 2 MiB; omit to fetch the page again"`
}

func (t *tools) retryImport(ctx context.Context, _ *mcp.CallToolRequest, in retryImportInput) (*mcp.CallToolResult, importJob, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, importJob{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, importJob{}, err
	}
	if len(in.PageHTML) > maxImportPageHTML {
		return nil, importJob{}, fmt.Errorf("%w: page_html must be at most %d MiB", errInvalidInput, maxImportPageHTML>>20)
	}
	user := identity.MustGetFromContext(ctx)
	upload, err := t.productImports.RetryImport(ctx, user.UserID, service.RetryImportInput{JobID: id, PageHTML: in.PageHTML})
	if err != nil {
		return nil, importJob{}, t.toolError(ctx, "retry_import", err)
	}
	return nil, toImportJob(upload), nil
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
