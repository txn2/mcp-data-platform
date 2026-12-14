// Package configwarn is where the platform reports a configuration warning
// (#1898). A warning is a log line and a count: config_validation_warnings_total
// under a bounded code, so a fleet sees a misconfiguration as a series and not
// only as a line somebody has to read. It also holds the checks the platform
// runs over its personas, connections and agent instructions at boot, and
// again for a persona written through the admin API.
//
// Some warnings are raised while the configuration file is read, before the
// observability layer exists. Those are counted here and handed to the
// recorder when Flush runs, so a boot warning is never lost to ordering.
package configwarn

import (
	"context"
	"log/slog"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
)

// The warning codes config_validation_warnings_total records. Each names one
// condition; the log line beside it carries the specifics.
const (
	// CodePersonaToolUnregistered: a persona's tools.allow names, without a
	// wildcard, a tool this deployment does not register.
	CodePersonaToolUnregistered = "persona_tool_unregistered"
	// CodePersonaIncoherent: a persona grants a capability it cannot complete.
	CodePersonaIncoherent = "persona_incoherent"
	// CodeAgentInstructionsUnknownTool: the agent instructions name a tool
	// this deployment does not register.
	CodeAgentInstructionsUnknownTool = "agent_instructions_unknown_tool"
	// CodeUnusedConnection: no persona's connection rules admit a connection.
	CodeUnusedConnection = "unused_connection"
	// CodeUnrecognizedKeys: the configuration file carries keys the platform
	// ignores.
	CodeUnrecognizedKeys = "unrecognized_keys"
	// CodeDeprecatedAPIVersion: the configuration names a deprecated apiVersion.
	CodeDeprecatedAPIVersion = "deprecated_api_version"
	// CodeDeprecatedKey: the configuration uses a renamed key.
	CodeDeprecatedKey = "deprecated_key"
	// CodePlaceholderUnexpanded: a ${...} placeholder named an unset variable.
	CodePlaceholderUnexpanded = "placeholder_unexpanded"
	// CodeEphemeralOAuthKey: the OAuth server signs with a per-process key.
	CodeEphemeralOAuthKey = "ephemeral_oauth_signing_key"
	// CodePortalNoObjectStorage: the portal has no object storage.
	CodePortalNoObjectStorage = "portal_no_object_storage"
	// CodeResourcesNoObjectStorage: managed resources have no object storage.
	CodeResourcesNoObjectStorage = "resources_no_object_storage"
	// CodeMemoryNoEmbedding: memory runs without an embedding provider.
	CodeMemoryNoEmbedding = "memory_no_embedding"
	// CodeExcludePersonaUnknown: calls.exclude_personas names no persona.
	CodeExcludePersonaUnknown = "exclude_persona_unknown"
	// CodeDeploymentIDUnset: an OTLP exporter is on with no deployment id.
	CodeDeploymentIDUnset = "deployment_id_unset"
	// CodeLoginRedirectIgnored: portal.login_redirect is set without OIDC
	// browser sign-in to redirect to.
	CodeLoginRedirectIgnored = "login_redirect_ignored"
	// CodeDestinationOutsidePrefix: a script destination names a bucket
	// outside its S3 connection's bucket_prefix, so every delivery to it is
	// refused (#2584).
	CodeDestinationOutsidePrefix = "script_destination_outside_prefix"
	// CodeSiteReservedLabel: a site's name is two characters, so each of its
	// <site>--<env> addresses is a label certificate authorities refuse
	// (#2611).
	CodeSiteReservedLabel = "site_reserved_label"
	// CodeSiteEnvironmentRenamed: migration 000239 is about to rename a
	// site's environment named dev, which has a domain, and give the name to
	// the site's working copy (#2608).
	CodeSiteEnvironmentRenamed = "site_environment_renamed"
	// CodeS3ReachesPlatformBucket: the credentials of an S3 connection a
	// persona may read buckets through list one of the platform's own
	// buckets. The S3 tools refuse it; the credentials still reach it (#2616).
	CodeS3ReachesPlatformBucket = "s3_connection_reaches_platform_bucket"
	// CodeS3ReachesBackupBucket: the credentials of an S3 connection a persona
	// may read buckets through list a bucket named for backups (#2616).
	CodeS3ReachesBackupBucket = "s3_connection_reaches_backup_bucket"
	// CodeSitePublicWithoutDomain: migration 000245 is about to make a public
	// site environment with no domain answer only to someone signed in
	// (#2619).
	CodeSitePublicWithoutDomain = "site_public_without_domain"
	// CodeWebhookDeleteDelayShort: webhooks.compactor.delete_delay is shorter
	// than the longest query the platform runs, so retention may delete a file
	// a running query has still to open (#3037).
	CodeWebhookDeleteDelayShort = "webhook_delete_delay_short"
)

// logKeyCode is the attribute every warning's log line carries its code under,
// so a log search and the metric name the condition the same way.
const logKeyCode = "code"

// pending holds the warnings raised before a recorder was installed.
//
//nolint:gochecknoglobals // the boot-time buffer Flush drains; one per process, as the recorder is
var pending = struct {
	sync.Mutex
	counts map[string]int64
}{counts: map[string]int64{}}

// Warn logs msg as a warning carrying code, and counts it. args are slog
// key/value pairs; values a caller supplies must already be sanitized.
func Warn(ctx context.Context, code, msg string, args ...any) {
	slog.WarnContext(ctx, msg, append(args, logKeyCode, code)...)
	pending.Lock()
	defer pending.Unlock()
	if m := opsobs.Metrics(); m != nil {
		m.RecordConfigWarning(ctx, code, 1)
		return
	}
	pending.counts[code]++
}

// Flush hands the warnings raised before the recorder existed to it. A no-op
// until opsobs has a recorder, and after the first Flush that finds one.
func Flush(ctx context.Context) {
	pending.Lock()
	defer pending.Unlock()
	m := opsobs.Metrics()
	if m == nil {
		return
	}
	for code, n := range pending.counts {
		m.RecordConfigWarning(ctx, code, n)
	}
	clear(pending.counts)
}
