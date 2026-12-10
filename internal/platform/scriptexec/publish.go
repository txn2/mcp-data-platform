package scriptexec

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/platform/dataregion"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// PublishData refreshes the data region of an output asset this script already
// publishes, writing the result as a new version of that asset (#1389).
//
// The split it implements: the presentation lives in the asset, versioned where
// documents are versioned; the data lives in the script, refreshed on the
// script's cadence. The write is structural — the payload replaces the interior
// of the ONE element the data-region selector resolves, through the same
// anchored-editing machinery manage_asset patch uses — which is what lets an
// edit made to the asset's markup coexist with the schedule: a refresh rewrites
// the island and nothing else, where a whole-document re-emit would destroy the
// edit at the next fire. Every refreshed version is a self-contained as-of
// snapshot: a public share of the dashboard needs no view-time fetch, and an
// old version still shows exactly the data it showed.
func (w *outputWriter) PublishData(ctx context.Context, req scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	// A data region is a property of a portal document, so the destination is
	// the portal by construction.
	destination := script.DestinationPortal
	ctx = w.producing(ctx)
	if err := w.refuseRepeat(req.Name, destination); err != nil {
		return nil, err
	}
	if prior := w.priorAttempt(req.Name, destination); prior != nil {
		return prior, nil
	}
	if !w.deps.ready() {
		return nil, fmt.Errorf("output %q cannot be refreshed: this deployment has no portal asset store or object storage configured", req.Name)
	}

	// The payload is serialized and bounded before any I/O: it depends on
	// nothing but the request, and refusing it here spares the network read of
	// a document that can itself be at the output ceiling.
	payload, err := scriptrun.FormatDataPayload(req.Name, req.Data)
	if err != nil {
		//nolint:wrapcheck // FormatDataPayload names the output and the corrective
		// action; a second wrap here would only repeat the output's name.
		return nil, err
	}
	asset, body, err := w.refreshTarget(ctx, req.Name)
	if err != nil {
		return nil, err
	}
	spliced, err := dataregion.Splice(req.Name, body, contenttype.Normalize(asset.ContentType), payload)
	if err != nil {
		return nil, err
	}

	version, changes, err := w.writeRefreshedVersion(ctx, asset, spliced)
	if err != nil {
		return nil, err
	}
	out := script.RunOutput{
		Name: req.Name, Destination: destination,
		AssetID: asset.ID, AssetVersion: version,
		Format: scriptrun.PublishFormat, RowCount: scriptrun.PublishRowCount(req.Data),
		Refresh: true, Bytes: len(payload), TableChanges: changes,
	}
	w.record(ctx, out)
	return &scriptrun.ExportResult{
		AssetID: asset.ID, AssetVersion: version, Bytes: len(payload), TableChanges: changes,
	}, nil
}

// refreshTarget resolves the asset a refresh names — through the same identity
// key an export writes under — and loads its current body. A name that resolves
// to nothing is a refusal that says how the presentation comes to exist, and a
// document of the wrong kind is refused before any bytes move.
func (w *outputWriter) refreshTarget(ctx context.Context, name string) (asset *portal.Asset, body string, err error) {
	asset, err = w.deps.Assets.GetByIdempotencyKey(ctx, w.script.Principal(), w.outputIdentityKey(name))
	// A lookup that FAILED is not an asset that does not exist. The export path
	// may conflate the two because its unique-key insert arbitrates either way;
	// here the answer is terminal — a script failure is never retried — so a
	// transient store error must not become the false, confident statement that
	// the dashboard is missing and should be re-published.
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", fmt.Errorf("resolving output %q: %w", name, err)
	}
	if asset == nil {
		return nil, "", fmt.Errorf("this script has no output asset named %q to refresh, and platform.publish_data replaces a region of an existing document rather than creating one; publish the dashboard once with platform.export(%q, body, format=\"html\") or format=\"jsx\", then refresh its data here",
			name, name)
	}
	ct := contenttype.Normalize(asset.ContentType)
	if ct != contenttype.HTML && ct != contenttype.JSX && ct != contenttype.Markdown {
		return nil, "", fmt.Errorf("output %q is a %s document, which carries no data region; only an html, jsx, or markdown document can be refreshed",
			name, asset.ContentType)
	}
	data, _, err := w.deps.S3.GetObject(ctx, asset.S3Bucket, asset.S3Key)
	if err != nil {
		return nil, "", fmt.Errorf("reading the current version of output %q: %w", name, err)
	}
	return asset, string(data), nil
}

// writeRefreshedVersion stores the spliced document as the asset's next
// version, through the same store step an export's write uses: an immutable
// per-run object and a version row whose summary names the script version and
// run that produced it.
func (w *outputWriter) writeRefreshedVersion(ctx context.Context, asset *portal.Asset, body string) (version int, tables []string, err error) {
	summary := w.changeSummary("data refresh: ")
	version, tables, err = w.storeVersion(ctx, asset.ID, scriptrun.OutputIdentity{
		ContentType: asset.ContentType,
		Extension:   contenttype.Extension(asset.ContentType),
	}, []byte(body), versionNote{summary: summary, metadata: w.versionMetadata(nil)})
	if err != nil {
		return 0, nil, fmt.Errorf("writing the refreshed version of output %q: %w", asset.Name, err)
	}
	return version, tables, nil
}
