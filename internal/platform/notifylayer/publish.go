package notifylayer

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// publishBodyBytes bounds how much of an asset's content becomes the body of
// a published document.
//
// It is far below the queue's own document cap. What is being built is a
// message somebody reads in a chat client, and an asset is not written to that
// size: past this much, the excerpt plus the link is a better message than the
// whole file would be, so the cut is made here rather than by each kind's
// transport.
const publishBodyBytes = 8000

// handlePublish publishes a portal asset to a channel, or to people by name
// (#3044). A channel's link opens for the people access names (#2088): a link
// share for signed_in and public, made or reused here, or the asset page for
// existing.
func (h *Handle) handlePublish(ctx context.Context, input notifyInput) (*mcp.CallToolResult, any, error) {
	if h.cfg.Assets == nil || h.cfg.Access == nil {
		return toolkit.ErrorResult("notify: publishing an asset is unavailable in this deployment; " +
			"use action=send with a link instead"), nil, nil
	}
	names, toPeople, err := peopleOf(input)
	if err != nil {
		return refused(err)
	}
	if toPeople {
		return h.publishToPeople(ctx, input, names)
	}
	return h.publishToChannel(ctx, input)
}

// publishToChannel posts the asset to the channel the call names.
func (h *Handle) publishToChannel(ctx context.Context, input notifyInput) (*mcp.CallToolResult, any, error) {
	mode, err := normalizeAccess(input.Access)
	if err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	c := h.resolveCaller(ctx)
	ch, target, err := h.destination(ctx, input, c)
	if err != nil {
		return refused(err)
	}
	asset, err := h.readableAsset(ctx, input.Asset, c)
	if err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	link, err := h.linkFor(ctx, asset, c, linkRequest{mode: mode, expiresIn: input.ExpiresIn, where: postedTo(*ch, target)})
	if err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	doc, err := h.documentFromAsset(ctx, asset, input.Message, link.url)
	if err != nil {
		h.withdraw(ctx, link)
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	doc.Key, doc.Target = strings.TrimSpace(input.Key), target.ID
	stamp(ctx, &doc, notification.DocumentScriptPublished, notification.DocumentNotifyPublished)
	result, ok := h.enqueueDocument(ctx, *ch, c, doc, input.RepeatAfter)
	if !ok || result.Queued == 0 {
		h.withdraw(ctx, link)
	}
	if !ok {
		return toolkit.ErrorResult("notify: " + result.Detail), nil, nil
	}
	result.Access = mode
	reportShare(&result, link)
	return toolkit.JSONResult(result), nil, nil
}

// destination is the channel a call names and, for a chat channel, the one of
// its bot's channels the post goes to.
func (h *Handle) destination(ctx context.Context, input notifyInput, c caller) (*notification.Channel, notification.ChatTarget, error) {
	ch, err := h.resolveChannel(ctx, input.Channel, c)
	if err != nil {
		return nil, notification.ChatTarget{}, err
	}
	target, err := h.resolveTarget(ctx, *ch, input.Target)
	return ch, target, err
}

// reportShare names the link share a post carries, once something was queued.
func reportShare(result *sendResult, link postLink) {
	if link.share != nil && result.Queued > 0 {
		result.ShareID, result.ExpiresAt = link.share.ID, link.share.ExpiresAt
	}
}

// readableAsset resolves the asset a publish names and refuses one the caller
// cannot read. Inside a script's run it is the script's own output of that
// name first, and an id otherwise (#3065); the same read check holds for both.
//
// An asset the caller cannot read is reported as not found, for the reason a
// channel they cannot reach is: distinguishing "exists but is not yours" from
// "does not exist" turns an id field into a way to enumerate other people's
// work.
func (h *Handle) readableAsset(ctx context.Context, named string, c caller) (*portaldomain.Asset, error) {
	id := assetID(named)
	if id == "" {
		return nil, errors.New("asset is required for action=publish")
	}
	own, hint, err := h.namedOutput(ctx, strings.TrimSpace(named))
	if err != nil {
		return nil, err
	}
	asset, err := h.cfg.Assets.Get(ctx, cmp.Or(own, id))
	if err != nil || asset == nil || asset.DeletedAt != nil || !h.cfg.Access.CanRead(ctx, asset, c.userID, c.email) {
		return nil, fmt.Errorf("no asset %q is available to this session%s", cmp.Or(own, id), hint)
	}
	return asset, nil
}

// assetID accepts the id on its own or the portal URL of the asset's page, so
// a person who pasted the link they were looking at does not have to find the
// id inside it.
func assetID(in string) string {
	in = strings.TrimSpace(in)
	if in == "" || !strings.Contains(in, "/") {
		return in
	}
	// Everything after the last separator, with any query or fragment the
	// browser's address bar carried removed.
	id := in[strings.LastIndex(in, "/")+1:]
	if at := strings.IndexAny(id, "?#"); at >= 0 {
		id = id[:at]
	}
	return id
}

// documentFromAsset turns an asset into the document a channel carries: the
// asset's name as the title, an excerpt of its content as the body, and the
// portal link.
//
// Content types a chat client cannot show as text -- a rendered HTML page, a
// JSX component, an image -- contribute no body. The message is then the
// asset's name, the sender's message and the link, which is what a reader
// would act on anyway: the page itself is the thing to open.
func (h *Handle) documentFromAsset(ctx context.Context, asset *portaldomain.Asset, message, link string) (notification.Document, error) {
	doc := notification.Document{
		Title:       asset.Name,
		Link:        link,
		Attachments: previewOf(asset),
	}
	var parts []string
	if message = strings.TrimSpace(message); message != "" {
		parts = append(parts, message)
	}
	if asset.Description != "" {
		parts = append(parts, asset.Description)
	}
	if readableAsText(asset.ContentType) {
		content, err := h.cfg.Assets.Content(ctx, asset)
		if err != nil {
			return doc, fmt.Errorf("reading the content of asset %q failed", asset.ID)
		}
		text := string(content)
		if isCSV(asset.ContentType) {
			text = csvTable(content)
		}
		if excerpt := excerptOf(text); excerpt != "" {
			parts = append(parts, excerpt)
		}
	}
	doc.Body = strings.Join(parts, "\n\n")
	if err := notification.ValidateDocument(doc); err != nil {
		return doc, err //nolint:wrapcheck // the message is already the caller's
	}
	return doc, nil
}

// assetLink builds the portal URL of an asset's page, or nothing when the
// deployment does not know its own public address.
func (h *Handle) assetLink(id string) string {
	if h.cfg.PortalURL == "" {
		return ""
	}
	return strings.TrimRight(h.cfg.PortalURL, "/") + "/portal/assets/" + id
}

// readableAsText reports whether an asset's content is worth putting in a
// message as it is stored.
func readableAsText(contentType string) bool {
	media, _, _ := strings.Cut(contentType, ";")
	switch strings.ToLower(strings.TrimSpace(media)) {
	case "text/markdown", "text/plain", "text/csv", "text/tab-separated-values",
		"application/json", "application/x-ndjson", "application/sql", "text/x-sql":
		return true
	default:
		return false
	}
}

// excerptOf cuts content to what a message should carry, at a line boundary,
// noting that it was cut. The link is already on the document, so a reader who
// wants the rest has it.
func excerptOf(content string) string {
	content = strings.TrimSpace(content)
	if content == "" || len(content) <= publishBodyBytes {
		return content
	}
	cut := content[:publishBodyBytes]
	if at := strings.LastIndex(cut, "\n"); at > publishBodyBytes/2 {
		cut = cut[:at]
	}
	return cut + "\n\n[truncated; open the asset for the rest]"
}

// previewOf attaches the asset's light tile, when it has one, so a chat reader
// sees what the report looks like before opening it.
func previewOf(asset *portaldomain.Asset) []notification.Attachment {
	if asset.ThumbnailS3Key == "" {
		return nil
	}
	return []notification.Attachment{{
		AssetID: asset.ID,
		Version: asset.CurrentVersion,
		Preview: true,
		Name:    previewName(asset.Name),
	}}
}

// previewName names a preview image after its asset.
func previewName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "preview"
	}
	return name + ".png"
}

// isCSV reports whether a content type is comma-separated values.
func isCSV(contentType string) bool {
	media, _, _ := strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(media), "text/csv")
}

// csvTableRows is how many data rows of a CSV asset a published message shows.
const csvTableRows = 50

// csvTable renders the head of a CSV file as a markdown table: the header and
// up to csvTableRows rows, then a line saying how many more there are. A file
// that does not parse is shown as written, which is still legible.
func csvTable(content []byte) string {
	r := csv.NewReader(bytes.NewReader(content))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil || len(records) == 0 {
		return string(content)
	}
	header, rows := records[0], records[1:]
	shown := rows[:min(len(rows), csvTableRows)]
	var b strings.Builder
	writeRow(&b, header)
	_, _ = b.WriteString("|" + strings.Repeat(" --- |", len(header)) + "\n")
	for _, row := range shown {
		writeRow(&b, row)
	}
	if rest := len(rows) - len(shown); rest > 0 {
		_, _ = fmt.Fprintf(&b, "\n%d more rows in the asset.\n", rest)
	}
	return b.String()
}

// writeRow writes one markdown table row, escaping the pipe a cell may hold.
func writeRow(b *strings.Builder, cells []string) {
	_, _ = b.WriteString("|")
	for _, cell := range cells {
		cell = strings.ReplaceAll(strings.ReplaceAll(cell, "|", "\\|"), "\n", " ")
		_, _ = b.WriteString(" " + cell + " |")
	}
	_, _ = b.WriteString("\n")
}
