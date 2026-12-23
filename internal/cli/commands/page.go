package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	clierrors "github.com/Coastal-Programs/notion-cli/v6/internal/errors"
	"github.com/Coastal-Programs/notion-cli/v6/internal/notion"
	"github.com/Coastal-Programs/notion-cli/v6/pkg/output"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// isTerminal reports whether stdin is an interactive terminal.
// It is a variable so tests can override it.
var isTerminal = func() bool {
	// Not a ModeCharDevice check: /dev/null is a character device but not a terminal.
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// RegisterPageCommands registers all page subcommands under root.
func RegisterPageCommands(root *cobra.Command) {
	pageCmd := &cobra.Command{
		Use:     "page",
		Aliases: []string{"p"},
		Short:   "Page operations",
		Long:    "Create, retrieve, update, and inspect Notion pages.",
	}

	pageCmd.AddCommand(
		newPageCreateCmd(),
		newPageRetrieveCmd(),
		newPageUpdateCmd(),
		newPagePropertyItemCmd(),
		newPageTrashCmd(),
		newPageRestoreCmd(),
		newPageMoveCmd(),
	)

	root.AddCommand(pageCmd)
}

// --- page create ---

func newPageCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "create",
		Aliases: []string{"c"},
		Short:   "Create a page",
		Long:    "Create a new Notion page under a parent page or database.",
		RunE:    runPageCreate,
	}

	cmd.Flags().StringP("parent-page-id", "p", "", "Parent page ID")
	cmd.Flags().StringP("parent-data-source-id", "d", "", "Parent database ID (must be a data source ID when --template is used)")
	cmd.Flags().StringP("file-path", "f", "", "Path to a markdown file for page content (sent as Notion-flavored Markdown)")
	cmd.Flags().StringP("title-property", "t", "Name", "Title property name")
	cmd.Flags().String("properties", "", "Properties as JSON string")
	cmd.Flags().String("icon-emoji", "", "Page icon as emoji (e.g. 💰)")
	cmd.Flags().String("icon-url", "", "Page icon as external image URL (https://...)")
	cmd.Flags().String("cover-url", "", "Page cover as external image URL (https://...)")
	cmd.Flags().String("template", "", "Apply a template: 'default', 'none', or a template page ID/URL (requires -d)")
	cmd.Flags().String("template-timezone", "", "IANA timezone for template @now/@today values (e.g. America/New_York)")
	cmd.Flags().Bool("wait", false, "Wait for template content to be applied before returning")
	cmd.Flags().Duration("wait-timeout", 30*time.Second, "Maximum time to wait with --wait")
	cmd.MarkFlagsMutuallyExclusive("icon-emoji", "icon-url")
	// The API rejects page content alongside a template (the template's own
	// content is applied asynchronously), so --file-path cannot be combined with it.
	cmd.MarkFlagsMutuallyExclusive("template", "file-path")
	addOutputFlags(cmd)

	return cmd
}

func runPageCreate(cmd *cobra.Command, _ []string) error {
	start := time.Now()

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	parentPageID, _ := cmd.Flags().GetString("parent-page-id")
	parentDBID, _ := cmd.Flags().GetString("parent-data-source-id")

	if parentPageID == "" && parentDBID == "" {
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeMissingRequired,
			Message: "Either --parent-page-id (-p) or --parent-data-source-id (-d) is required",
			Suggestions: []string{
				"Use -p <page_id> to create a child page",
				"Use -d <database_id> to create a database row",
			},
		})
	}

	templateParam, hasTemplate, err := buildTemplateParam(cmd)
	if err != nil {
		return handleError(cmd, err)
	}
	if hasTemplate && parentDBID == "" {
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeInvalidRequest,
			Message: "--template requires --parent-data-source-id (-d)",
			Suggestions: []string{
				"Templates belong to a data source; use -d <data_source_id>",
				"List available templates with: notion-cli data-source templates <data_source_id>",
			},
		})
	}

	// --wait only has meaning while waiting for template content to be applied.
	// Failing fast beats silently ignoring the flag.
	wait, _ := cmd.Flags().GetBool("wait")
	if (wait || cmd.Flags().Changed("wait-timeout")) && !hasTemplate {
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeInvalidRequest,
			Message: "--wait and --wait-timeout require --template",
			Suggestions: []string{
				"Only templated creates apply content asynchronously; add --template default",
				"Drop --wait to return as soon as the page is created",
			},
		})
	}

	body := map[string]any{}

	// Set parent.
	if parentDBID != "" {
		id, err := resolveID(parentDBID)
		if err != nil {
			return handleError(cmd, err)
		}
		// Templates are a per-data-source concept and Notion's templates guide
		// requires a data_source_id parent when applying one. The non-template
		// path keeps sending database_id so existing callers are unaffected.
		if hasTemplate {
			body["parent"] = map[string]any{
				"type":           "data_source_id",
				"data_source_id": id,
			}
		} else {
			body["parent"] = map[string]any{
				"type":        "database_id",
				"database_id": id,
			}
		}
	} else {
		id, err := resolveID(parentPageID)
		if err != nil {
			return handleError(cmd, err)
		}
		body["parent"] = map[string]any{
			"type":    "page_id",
			"page_id": id,
		}
	}

	// Parse properties.
	propsJSON, _ := cmd.Flags().GetString("properties")
	if propsJSON != "" {
		var props map[string]any
		if err := json.Unmarshal([]byte(propsJSON), &props); err != nil {
			return handleError(cmd, clierrors.InvalidJSON(fmt.Sprintf("--properties: %s", err)))
		}
		body["properties"] = props
	}

	// Page content: Notion parses Notion-flavored Markdown natively on
	// POST /v1/pages (inline formatting, tables, nested lists), and unlike the
	// `children` array it is not capped at 100 blocks.
	// See https://developers.notion.com/reference/post-page.
	filePath, _ := cmd.Flags().GetString("file-path")
	if filePath != "" {
		content, err := os.ReadFile(filePath)
		if err != nil {
			return handleError(cmd, &clierrors.NotionCLIError{
				Code:    clierrors.CodeInvalidRequest,
				Message: fmt.Sprintf("Cannot read file: %s", err),
			})
		}
		if strings.TrimSpace(string(content)) != "" {
			body["markdown"] = string(content)
		}

		// If no properties set, create a title from the filename.
		if propsJSON == "" {
			titleProp, _ := cmd.Flags().GetString("title-property")
			body["properties"] = map[string]any{
				titleProp: map[string]any{
					"title": []map[string]any{
						{"text": map[string]any{"content": fileBaseName(filePath)}},
					},
				},
			}
		}
	}

	// Ensure at least empty properties for database pages.
	if _, ok := body["properties"]; !ok && parentDBID != "" {
		body["properties"] = map[string]any{}
	}

	// Icon / cover.
	icon, cover, hasIcon, hasCover, err := buildIconCover(cmd, false)
	if err != nil {
		return handleError(cmd, err)
	}
	if hasIcon {
		body["icon"] = icon
	}
	if hasCover {
		body["cover"] = cover
	}

	if hasTemplate {
		body["template"] = templateParam
	}

	result, err := client.PageCreate(cmd.Context(), body)
	if err != nil {
		return handleError(cmd, err)
	}

	if wait {
		if id, ok := result["id"].(string); ok {
			timeout, _ := cmd.Flags().GetDuration("wait-timeout")
			waitForTemplateContent(cmd, client, id, timeout)
		}
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page create", start)
	return nil
}

// waitForTemplateContent polls a freshly created page until the template's
// blocks appear. Notion applies templates asynchronously and offers no job
// status endpoint, so polling is the only signal available.
//
// A timeout is never an error: the page exists either way, and re-issuing the
// create would re-apply the template and duplicate its content.
func waitForTemplateContent(cmd *cobra.Command, client *notion.Client, pageID string, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
	defer cancel()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		children, err := client.BlockChildrenList(ctx, pageID, notion.QueryParams{})
		if err == nil {
			if results, ok := children["results"].([]any); ok && len(results) > 0 {
				return
			}
		}

		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
				"warning: template content not visible after %s; Notion may still be applying it to page %s\n",
				timeout, pageID)
			return
		case <-ticker.C:
		}
	}
}

// --- page retrieve ---

func newPageRetrieveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "retrieve <page_id>",
		Aliases: []string{"r", "get"},
		Short:   "Retrieve a page",
		Long:    "Retrieve a Notion page by ID.",
		Args:    cobra.ExactArgs(1),
		RunE:    runPageRetrieve,
	}

	addOutputFlags(cmd)

	return cmd
}

func runPageRetrieve(cmd *cobra.Command, args []string) error {
	start := time.Now()

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	pageID, err := resolveID(args[0])
	if err != nil {
		return handleError(cmd, err)
	}

	result, err := client.PageRetrieve(cmd.Context(), pageID)
	if err != nil {
		return handleError(cmd, err)
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page retrieve", start)
	return nil
}

// --- page update ---

func newPageUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "update <page_id>",
		Aliases: []string{"u"},
		Short:   "Update a page",
		Long:    "Update an existing Notion page's properties or archive state.",
		Args:    cobra.ExactArgs(1),
		RunE:    runPageUpdate,
	}

	cmd.Flags().BoolP("archived", "a", false, "Archive the page")
	cmd.Flags().BoolP("unarchive", "u", false, "Unarchive the page")
	cmd.Flags().String("properties", "", "Properties as JSON string")
	cmd.Flags().String("icon-emoji", "", "Page icon as emoji, or 'none' to clear")
	cmd.Flags().String("icon-url", "", "Page icon as external image URL, or 'none' to clear")
	cmd.Flags().String("cover-url", "", "Page cover as external image URL, or 'none' to clear")
	cmd.MarkFlagsMutuallyExclusive("archived", "unarchive")
	cmd.MarkFlagsMutuallyExclusive("icon-emoji", "icon-url")
	addOutputFlags(cmd)

	return cmd
}

func runPageUpdate(cmd *cobra.Command, args []string) error {
	start := time.Now()

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	pageID, err := resolveID(args[0])
	if err != nil {
		return handleError(cmd, err)
	}

	body := map[string]any{}

	// Archive / unarchive.
	// Notion API 2026-03-11 renamed `archived` -> `in_trash`.
	if archived, _ := cmd.Flags().GetBool("archived"); archived {
		body["in_trash"] = true
	}
	if unarchive, _ := cmd.Flags().GetBool("unarchive"); unarchive {
		body["in_trash"] = false
	}

	// Properties.
	propsJSON, _ := cmd.Flags().GetString("properties")
	if propsJSON != "" {
		var props map[string]any
		if err := json.Unmarshal([]byte(propsJSON), &props); err != nil {
			return handleError(cmd, clierrors.InvalidJSON(fmt.Sprintf("--properties: %s", err)))
		}
		body["properties"] = props
	}

	// Icon / cover (allow 'none' to clear).
	icon, cover, hasIcon, hasCover, err := buildIconCover(cmd, true)
	if err != nil {
		return handleError(cmd, err)
	}
	if hasIcon {
		body["icon"] = icon
	}
	if hasCover {
		body["cover"] = cover
	}

	if len(body) == 0 {
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeMissingRequired,
			Message: "No updates specified",
			Suggestions: []string{
				"Use --properties to update page properties",
				"Use --archived to archive the page",
				"Use --unarchive to unarchive the page",
				"Use --icon-emoji, --icon-url, or --cover-url to set/clear icon/cover",
			},
		})
	}

	result, err := client.PageUpdate(cmd.Context(), pageID, body)
	if err != nil {
		return handleError(cmd, err)
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page update", start)
	return nil
}

// --- page property-item ---

func newPagePropertyItemCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "property-item <page_id> <property_id>",
		Aliases: []string{"pi", "prop"},
		Short:   "Retrieve a page property item",
		Long:    "Retrieve the value of a specific property from a page.",
		Args:    cobra.ExactArgs(2),
		RunE:    runPagePropertyItem,
	}

	addOutputFlags(cmd)

	return cmd
}

func runPagePropertyItem(cmd *cobra.Command, args []string) error {
	start := time.Now()

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	pageID, err := resolveID(args[0])
	if err != nil {
		return handleError(cmd, err)
	}

	propID := args[1] // property_id is used as-is (not a UUID)
	if strings.ContainsAny(propID, "/\\") {
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeInvalidRequest,
			Message: "property ID contains invalid characters",
		})
	}

	result, err := client.PagePropertyRetrieve(cmd.Context(), pageID, propID, notion.QueryParams{})
	if err != nil {
		return handleError(cmd, err)
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page property-item", start)
	return nil
}

// --- page trash ---

func newPageTrashCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trash <page_id>",
		Short: "Move a page to trash",
		Long:  "Move a Notion page to trash (sets in_trash: true). Requires --yes in non-interactive environments.",
		Args:  cobra.ExactArgs(1),
		RunE:  runPageTrash,
	}

	cmd.Flags().Bool("yes", false, "Skip confirmation prompt")
	addOutputFlags(cmd)

	return cmd
}

func runPageTrash(cmd *cobra.Command, args []string) error {
	start := time.Now()

	yes, _ := cmd.Flags().GetBool("yes")

	if !yes && !isTerminal() {
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeMissingRequired,
			Message: "--yes flag is required in non-interactive environments",
			Suggestions: []string{
				"Add --yes to confirm the operation: notion-cli page trash <page_id> --yes",
			},
		})
	}

	if !yes && isTerminal() {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Trash page %s? [y/N]: ", args[0])
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Scan()
		response := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if response != "y" && response != "yes" {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Aborted.")
			return nil
		}
	}

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	pageID, err := resolveID(args[0])
	if err != nil {
		return handleError(cmd, err)
	}

	result, err := client.PageTrash(cmd.Context(), pageID)
	if err != nil {
		return handleError(cmd, err)
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page trash", start)
	return nil
}

// --- page restore ---

func newPageRestoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restore <page_id>",
		Short: "Restore a trashed page",
		Long:  "Restore a trashed Notion page (sets in_trash: false).",
		Args:  cobra.ExactArgs(1),
		RunE:  runPageRestore,
	}

	addOutputFlags(cmd)

	return cmd
}

func runPageRestore(cmd *cobra.Command, args []string) error {
	start := time.Now()

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	pageID, err := resolveID(args[0])
	if err != nil {
		return handleError(cmd, err)
	}

	result, err := client.PageRestore(cmd.Context(), pageID)
	if err != nil {
		return handleError(cmd, err)
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page restore", start)
	return nil
}

// --- page move ---

func newPageMoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "move <page_id>",
		Short: "Move a page to a new parent",
		Long:  "Move a Notion page under another page or into a data source.",
		Args:  cobra.ExactArgs(1),
		RunE:  runPageMove,
	}

	cmd.Flags().String("parent", "", "New parent page ID")
	cmd.Flags().String("data-source", "", "New parent data source ID")
	// Hidden but kept, so scripts that pass it get an explanation, not "unknown flag".
	cmd.Flags().Bool("workspace", false, "Not supported by the Notion API")
	_ = cmd.Flags().MarkHidden("workspace")
	cmd.MarkFlagsMutuallyExclusive("parent", "data-source", "workspace")
	addOutputFlags(cmd)

	return cmd
}

func runPageMove(cmd *cobra.Command, args []string) error {
	start := time.Now()

	parentID, _ := cmd.Flags().GetString("parent")
	dataSourceID, _ := cmd.Flags().GetString("data-source")
	workspace, _ := cmd.Flags().GetBool("workspace")

	var parentBody map[string]any
	switch {
	case workspace:
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeInvalidRequest,
			Message: "--workspace is not supported: the Notion API cannot move a page to the workspace root",
			Suggestions: []string{
				"Use --parent <page_id> or --data-source <data_source_id>",
				"To move a page to the workspace root, drag it there in the Notion app",
			},
		})
	case parentID != "":
		id, err := resolveID(parentID)
		if err != nil {
			return handleError(cmd, err)
		}
		parentBody = map[string]any{
			"parent": map[string]any{
				"type":    "page_id",
				"page_id": id,
			},
		}
	case dataSourceID != "":
		id, err := resolveID(dataSourceID)
		if err != nil {
			return handleError(cmd, err)
		}
		parentBody = map[string]any{
			"parent": map[string]any{
				"type":           "data_source_id",
				"data_source_id": id,
			},
		}
	default:
		return handleError(cmd, &clierrors.NotionCLIError{
			Code:    clierrors.CodeMissingRequired,
			Message: "one of --parent or --data-source is required",
			Suggestions: []string{
				"Use --parent <page_id> to move under a page",
				"Use --data-source <data_source_id> to move under a data source",
			},
		})
	}

	client, err := newClientForCommand(cmd)
	if err != nil {
		return handleError(cmd, err)
	}

	pageID, err := resolveID(args[0])
	if err != nil {
		return handleError(cmd, err)
	}

	result, err := client.PageMove(cmd.Context(), pageID, parentBody)
	if err != nil {
		return handleError(cmd, err)
	}

	p := output.NewPrinter(outputFormat(cmd))
	p.PrintSuccess(result, "page move", start)
	return nil
}

// buildTemplateParam reads the --template and --template-timezone flags and
// returns the `template` object for POST /v1/pages. The second return value
// reports whether the key should be set on the request body at all: "none" and
// an empty value both omit it, which is the API's implicit default.
func buildTemplateParam(cmd *cobra.Command) (map[string]any, bool, error) {
	template, _ := cmd.Flags().GetString("template")
	timezone, _ := cmd.Flags().GetString("template-timezone")

	if template == "" || template == "none" {
		if timezone != "" {
			return nil, false, &clierrors.NotionCLIError{
				Code:    clierrors.CodeInvalidRequest,
				Message: "--template-timezone requires --template",
				Suggestions: []string{
					"Add --template default to apply the data source's default template",
					"Add --template <template_page_id> to apply a specific template",
				},
			}
		}
		return nil, false, nil
	}

	param := map[string]any{}
	if template == "default" {
		param["type"] = "default"
	} else {
		id, err := resolveID(template)
		if err != nil {
			return nil, false, err
		}
		param["type"] = "template_id"
		param["template_id"] = id
	}
	if timezone != "" {
		param["timezone"] = timezone
	}
	return param, true, nil
}

// buildIconCover reads the --icon-emoji, --icon-url, and --cover-url flags and
// returns the corresponding Notion API values. When allowClear is true the
// literal value "none" produces a JSON null payload (used by `page update` to
// clear a previously set icon or cover). The hasIcon/hasCover return values
// indicate whether the caller should set the field on the request body at all.
func buildIconCover(cmd *cobra.Command, allowClear bool) (icon, cover any, hasIcon, hasCover bool, err error) {
	emoji, _ := cmd.Flags().GetString("icon-emoji")
	iconURL, _ := cmd.Flags().GetString("icon-url")
	coverURL, _ := cmd.Flags().GetString("cover-url")

	if emoji != "" {
		hasIcon = true
		if allowClear && emoji == "none" {
			icon = nil
		} else {
			icon = map[string]any{"type": "emoji", "emoji": emoji}
		}
	} else if iconURL != "" {
		hasIcon = true
		if allowClear && iconURL == "none" {
			icon = nil
		} else {
			if vErr := validateExternalURL(iconURL, "--icon-url"); vErr != nil {
				return nil, nil, false, false, vErr
			}
			icon = map[string]any{
				"type":     "external",
				"external": map[string]any{"url": iconURL},
			}
		}
	}

	if coverURL != "" {
		hasCover = true
		if allowClear && coverURL == "none" {
			cover = nil
		} else {
			if vErr := validateExternalURL(coverURL, "--cover-url"); vErr != nil {
				return nil, nil, false, false, vErr
			}
			cover = map[string]any{
				"type":     "external",
				"external": map[string]any{"url": coverURL},
			}
		}
	}

	return icon, cover, hasIcon, hasCover, nil
}

// validateExternalURL ensures the value is a parseable http(s) URL.
func validateExternalURL(raw, flag string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return &clierrors.NotionCLIError{
			Code:    clierrors.CodeInvalidRequest,
			Message: fmt.Sprintf("%s must be a valid http(s) URL", flag),
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return &clierrors.NotionCLIError{
			Code:    clierrors.CodeInvalidRequest,
			Message: fmt.Sprintf("%s scheme must be http or https (got %q)", flag, u.Scheme),
		}
	}
	return nil
}

// fileBaseName extracts a human-readable name from a file path.
func fileBaseName(path string) string {
	name := filepath.Base(path)
	// Strip extension.
	if dot := strings.LastIndex(name, "."); dot > 0 {
		name = name[:dot]
	}
	// Replace dashes/underscores with spaces.
	name = strings.ReplaceAll(name, "-", " ")
	name = strings.ReplaceAll(name, "_", " ")
	return name
}
