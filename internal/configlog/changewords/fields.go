package changewords

import (
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/configlog"
)

// OtherFields is what a person reads for changed keys the thing does not have.
const OtherFields = "Other fields"

// Words that fields of several things share.
const (
	told            = "Recipients"
	wordName        = "Name"
	wordDescription = "Description"
	wordUser        = "Username"
	wordEncryption  = "Encryption"
	wordAddress     = "URL"
	wordOAuthApp    = "Client registration"
	wordType        = "Type"
)

// Keys that several tables here have.
const (
	keyEnabled  = "enabled"
	keyPersonas = "personas"
	keyCatalog  = "catalog"
)

// ofSection are the fields of a setting, by the key of its section or the
// start of it. A field that says the same everywhere is in common.
var ofSection = map[string]map[string]string{
	"smtp": {
		keyEnabled: "Send email", "host": "Server", "username": wordUser, "from": "Sender address",
		"from_name": "Sender name", "tls_mode": wordEncryption,
	},
	"general_feedback": {"acknowledge_author": "Send a receipt to the author"},
	"platform_feedback": {
		keyEnabled: "Allow AI agents to report problems and ideas", keyPersonas: "Allow reports from",
		"session_limit": "Reports per session", "persona_daily_limit": "Reports per day, for each persona",
	},
	"appdb_health": {
		"interval_seconds": "Check every", "history_days": "Keep history for",
		"long_running_seconds":        "Report a query as long-running after",
		"transaction_id_age":          "Transactions since the last vacuum",
		"idle_in_transaction_seconds": "Oldest open transaction", "connections_percent": "Connections in use",
		"invalid_indexes": "Invalid indexes", "dead_tuple_percent": "Space used by deleted rows",
		"drift_objects": "Differences from the migrations",
	},
	"approval_queue_alert": {
		keyEnabled: "Send reminders about waiting approvals", "pending_threshold": "Number of requests waiting",
		"oldest_pending_days": "Waiting longer than", "cooldown_hours": "Remind again after",
		"remind_person_days": "Remind them after", "show_others_days": "Show to all administrators after",
	},
	"review_queue_alert": {
		keyEnabled: "Send reminders about waiting suggestions", "pending_threshold": "Number of suggestions waiting",
		"oldest_pending_days": "Waiting longer than", "cooldown_hours": "Remind again after",
	},
	"connection_auth_alert": {
		keyEnabled: "Alert when a connection is signed out", "escalate_after_hours": "Notify the other recipients after",
	},
	"storage": {
		"database_limit_bytes": "Database size limit", "budgets": "Bucket size limits",
		"seaweedfs": "SeaweedFS servers", "history_days": "Keep history for",
		"used_percent": "Space used", "days_left": "Days until full",
	},
	"webhook_alert": {
		"spool_fill_percent": "Buffer used", "spool_age_percent": "Longest wait in the buffer",
		"drain_failures": "Consecutive failures", "drain_failing_minutes": "Event storage failing for",
		"not_reporting_seconds":     "Server not reporting for",
		"spool_volume_free_percent": "Free disk space", "defaults": "Default thresholds",
		"sources": "Custom thresholds for a source",
	},
	"maps": {
		keyEnabled: "Show streets on maps", "s3_connection": "Storage connection", "bucket": "Bucket", "max_zoom": "Level of detail",
		"source_url": "Map source", "allowed_origins": "Allowed websites",
	},
	"sites": {
		"pages_domain": "Pages domain", "max_release_files": "Files per release", "max_file_bytes": "Largest file",
		"max_release_bytes": "Release size", "crawl_max_pages": "Pages per website copy",
		"crawl_max_bytes": "Size of a website copy", "releases_keep": "Number of releases to keep",
		"releases_mode": "Daily cleanup", "traffic_enabled": "Collect traffic statistics",
		"traffic_minute_hours":   "Keep per-minute data for",
		"traffic_hour_days":      "Keep per-hour data for",
		"identity_private_cidrs": "Allowed private address ranges", "dns_instructions": "Custom domain instructions",
		"domain_addresses": "IP addresses for custom domains",
		"domain_target":    "CNAME target for custom domains",
	},
	"portal_embeds": {"hosts": "Allowed websites"},
	"resources": {
		"zip_max_bytes": "Folder download size", "max_upload_bytes": "Largest upload",
		"extract_max_members": "Files in an archive", "extract_max_member_bytes": "Largest file in an archive",
		"extract_max_total_bytes": "Unpacked size of an archive",
	},
	"file_scan": {
		keyEnabled: "Scan uploaded files",
		"address":  "ClamAV server address", "timeout_seconds": "Timeout",
		"max_bytes": "Largest file to scan",
	},
	keyPersonas:       {"combine": "When several personas apply"},
	"access_requests": {"reveal_names": "Show the item’s name", "expire_days": "Requests expire after"},
	"draft_limits":    {keyPersonas: "Longer limits for personas"},
	keyCatalog:        {"scan_interval": "Scan schedule", "exclusions": "Excluded from scans"},
	groupStart: {
		"label": wordName, Description: wordDescription, "kinds": "Available for", "every_project": "Add it to every project",
		"every_epic": "Add it to every epic", "every_work_item": "Add it to every work item",
		"visibility": "Default visibility of new attributes", "attributes": "Attributes", "position": "Order of the groups",
	},
	logStart: {
		"label": wordName, Description: wordDescription, "attributes": "Fields", "on": "Recorded on", "every_project": "On for every project",
		"others": "Who records for others", "budget": "Compared with",
	},
	"bot_check/": {
		"provider": wordType, "site_key": "Site key", "secret_name": "Secret key", "difficulty": "Difficulty",
		"max_difficulty": "Highest level", "rate_threshold": "Increase the difficulty after",
		"challenge_ttl_seconds": "Challenge expires after",
	},
	"channel/": {
		"kind": wordType, keyEnabled: "On or off", Description: wordDescription, "connection": "API connection",
		"target": "Channel ID", "recipients": "Addresses", "mode": "Send",
		"repeat_after_seconds": "Suppress repeated alerts for", "max_per_hour": "Rate limit, messages per hour",
		"format": "Message format", "delivery_list": "Email preferences", "reply_to": "Reply-to address",
	},
	"integration/": {"script_id": "Automation", "interval_seconds": "Run at least every"},
}

// common are the fields of a setting that say the same in every section.
var common = map[string]string{"recipients": told}

// ofPersona are a persona's fields.
var ofPersona = map[string]string{
	"display_name": wordName, Description: wordDescription, "roles": "Roles", "tools_allow": "Tools", "tools_deny": "Tools",
	"connections_allow": "Connections", "connections_deny": "Connections", "api_routes": "API endpoints",
	"context": "Description and instructions for assistants", "priority": "Priority", "service_account": wordType,
	"portal": "Portal access", "external": wordType, "allow_sharing": "Can share their items",
	"message_people": "Can message people",
}

// ofConnection are the fields of every kind of connection.
var ofConnection = byName([][2]string{
	{"connection_name", wordName},
	{Description, wordDescription},
	{"read_only", "Read-only"},
	{"timeout", "Timeout"},
	{"host", "Host"},
	{"port", "Port"},
	{"user", wordUser},
	{"username", wordUser},
	{"password", "Password"},
	{"credential", "Key or token"},
	{keyCatalog, "Catalog"},
	{"schema", "Schema"},
	{"ssl", "Use TLS"},
	{"ssl_verify", "Verify certificate"},
	{"standalone", "Ignore the settings of the default connection"},
	{"default_limit", "Default row limit"},
	{"max_limit", "Maximum rows"},
	{"scratch", "Scratch tables"},
	{"elicitation", "Confirm large queries"},
	{"progress_enabled", "Report progress"},
	{"access_key_id", "Access key ID"},
	{"secret_access_key", "Secret access key"},
	{"session_token", "Session token"},
	{"bucket_prefix", "Bucket prefix"},
	{"disable_ssl", wordEncryption},
	{"endpoint", wordAddress},
	{"max_get_size", "Maximum download size"},
	{"max_put_size", "Maximum upload size"},
	{"profile", "Profile"},
	{"public_endpoint", "URL for browsers"},
	{"region", "Region"},
	{"use_path_style", "Path-style URLs"},
	{"auth_mode", "Authentication"},
	{"call_timeout", "Call timeout"},
	{"connect_timeout", "Connection timeout"},
	{"oauth", "OAuth"},
	{"oauth_authorization_url", "Authorization URL"},
	{"oauth_client_id", "Client ID"},
	{"oauth_client_secret", "Client secret"},
	{"oauth_endpoint_auth_style", "Client authentication"},
	{"oauth_grant", "Grant type"},
	{"oauth_pkce", "Use PKCE"},
	{"oauth_prompt", "Sign-in prompt"},
	{"oauth_registration", wordOAuthApp},
	{"oauth_registration_access_token", wordOAuthApp},
	{"oauth_registration_details", wordOAuthApp},
	{"oauth_scope", "Scopes"},
	{"oauth_scope_placement", "Scope location"},
	{"oauth_token_url", "Token URL"},
	{"oauth_token_lifetime", "Access token lifetime"},
	{"oauth2_refresh_max_lifetime", "Maximum sign-in lifetime"},
	{"oauth_username", wordUser},
	{"oauth_password", "Password"},
	{"tls_ca_bundle_pem", "Trusted certificates (CA)"},
	{"trace_propagation", "Send trace headers"},
	{"trust_level", "Trust level"},
	{"additional_hosts", "Additional hosts"},
	{"api_key_header", "Header name"},
	{"api_key_param", "Parameter name"},
	{"api_key_placement", "Key location"},
	{"aws_access_key_id", "Access key ID"},
	{"aws_region", "Region"},
	{"aws_secret_access_key", "Secret access key"},
	{"aws_service", "Service"},
	{"base_url", wordAddress},
	{"endpoint_url", wordAddress},
	{"catalog_id", "API description"},
	{"fill_secrets", "Stored secrets in calls"},
	{"handler", "Handler"},
	{"google_service_account_json", "Service account key file"},
	{"google_service_account_secret", "Service account key file from Secrets"},
	{"hmac_algorithm", "Algorithm"},
	{"hmac_encoding", "Signature encoding"},
	{"hmac_header_format", "Header format"},
	{"hmac_id_header", "ID header"},
	{"hmac_prefix", "Signature prefix"},
	{"hmac_preset", "Signature format"},
	{"hmac_signature_header", "Signature header"},
	{"hmac_signed", "Signed content"},
	{"hmac_timestamp_header", "Timestamp header"},
	{"hmac_timestamp_unit", "Timestamp unit"},
	{"identity_passthrough", "Send the caller’s identity"},
	{"jwt_algorithm", "Algorithm"},
	{"jwt_audience", "Audience (aud)"},
	{"jwt_client_secret", "Shared secret"},
	{"jwt_issued_at_skew", "Clock skew"},
	{"jwt_issuer", "Issuer (iss)"},
	{"jwt_key_id", "Key ID (kid)"},
	{"jwt_private_key_pem", "Private key"},
	{"jwt_subject", "Subject (sub)"},
	{"jwt_token_lifetime", "Token lifetime"},
	{"keep_call_arguments", "Log request data"},
	{"max_concurrent_calls", "Maximum concurrent calls"},
	{"max_file_mb", "Maximum upload size"},
	{"max_response_bytes", "Maximum response size"},
	{"mtls_client_cert_pem", "Client certificate"},
	{"mtls_client_key_pem", "Private key of the client certificate"},
	{"path_secret", "Secret part of the URL"},
	{"self_dispatch", "Calls to this portal"},
	{"session_capture", "Additional values to save"},
	{"session_expired_marker", "Response text for an expired session"},
	{"session_expired_statuses", "Status codes for an expired session"},
	{"session_login_body", "Sign-in request body"},
	{"session_login_content_type", "Sign-in content type"},
	{"session_login_headers", "Sign-in headers"},
	{"session_login_method", "Sign-in method"},
	{"session_login_secret", "Sign-in secret"},
	{"session_login_url", "Sign-in URL"},
	{"session_logout_method", "Sign-out method"},
	{"session_logout_url", "Sign-out URL"},
	{"session_token_header", "Token header"},
	{"session_token_prefix", "Token prefix"},
	{"session_token_source", "Token location"},
	{"session_ttl", "Session lifetime"},
	{"static_headers", "Additional headers"},
	{"max_query_depth", "Maximum query depth"},
	{"namespace_depth", "Maximum namespace depth"},
	{"schema_validation", "Schema validation"},
	{"database", "Database"},
	{"sslmode", wordEncryption},
	{"max_conns", "Maximum connections"},
	{"statement_timeout", "Query timeout"},
	{"max_rows", "Maximum rows"},
	{"iter_max_rows", "Maximum rows read in batches"},
	{"copy_max_rows", "Maximum rows per load"},
	{"copy_max_bytes", "Maximum load size"},
	{"statement_cache", "Cache prepared statements"},
	{"pool_wait_timeout", "Connection pool timeout"},
	{"transaction_idle_timeout", "Idle transaction timeout"},
	{"schema_apply_personas", "Personas that can apply migrations"},
	{"schema_ledger", "Migration history table"},
	{"test_connection", "Test database"},
	{"persona_roles", "Database role of each persona"},
	{"persona_role_passwords", "Passwords of the database roles"},
})

// byName is a list of names and words as a map.
func byName(list [][2]string) map[string]string {
	out := make(map[string]string, len(list))
	for _, one := range list {
		out[one[0]] = one[1]
	}
	return out
}

// fieldsOf is the words for the fields of a thing.
func fieldsOf(kind, key string) map[string]string {
	switch kind {
	case Persona:
		return ofPersona
	case Connection:
		return ofConnection
	case Setting:
		if words, ok := ofSection[key]; ok {
			return words
		}
		if start := partOf(key); start != "" {
			return ofSection[start]
		}
	}
	return nil
}

// Fields is what a person calls the changed fields of a thing, in the order of
// the names, each once. Other fields are last.
func Fields(kind, key string, names []string) []string {
	words := fieldsOf(kind, key)
	out, others := []string{}, false
	for _, name := range names {
		word := fieldWord(kind, words, name)
		if word == OtherFields {
			others = true
			continue
		}
		if !slices.Contains(out, word) {
			out = append(out, word)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if others {
		out = append(out, OtherFields)
	}
	return out
}

func fieldWord(kind string, words map[string]string, name string) string {
	if word, ok := words[name]; ok {
		return word
	}
	if word, ok := common[name]; ok && kind == Setting {
		return word
	}
	// Every field a connection can have is in words, so another name is one
	// somebody typed.
	if kind == Connection || name == configlog.OtherFields || !fieldName.MatchString(name) {
		return OtherFields
	}
	return plain(name)
}

// fieldName is how this program writes the name of a field. A stored name that
// is written another way may be a value somebody typed as a key.
var fieldName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// shortWords are written in capitals wherever a name of a field has them.
var shortWords = []string{"api", "aws", "ca", "cors", "dns", "html", "http", "https", "id", "ip", "json", "jwt", "mcp", "oidc", "pdf", "s3", "sql", "ssl", "tls", "ttl", "uri", "url"}

// plain is a name of this program as words: "max_api_calls" is "Max API calls".
func plain(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range words {
		switch {
		case slices.Contains(shortWords, w):
			words[i] = strings.ToUpper(w)
		case i == 0 && w != "":
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// everyField is the words each name of a field has, in any thing.
func everyField() map[string][]string {
	out := map[string][]string{}
	add := func(words map[string]string) {
		for name, word := range words {
			out[name] = append(out[name], word)
		}
	}
	for _, words := range ofSection {
		add(words)
	}
	add(common)
	add(ofPersona)
	add(ofConnection)
	return out
}
