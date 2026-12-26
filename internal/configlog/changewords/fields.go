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
	told            = "Who is told"
	wordName        = "Name"
	wordDescription = "Description"
	wordUser        = "User"
	wordEncryption  = "Encryption"
	wordAddress     = "Address"
	wordOAuthApp    = "The app at the other system"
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
		keyEnabled: "Send email", "host": "Server", "username": "Sign-in name", "from": "Sender address",
		"from_name": "Sender name", "tls_mode": "Connection",
	},
	"general_feedback": {"acknowledge_author": "Email the writer that the post has arrived"},
	"platform_feedback": {
		keyEnabled: "AI agents can report problems and ideas", keyPersonas: "Agents of people who have",
		"session_limit": "Reports in one session", "persona_daily_limit": "Reports in a day, for each persona",
	},
	"appdb_health": {
		"interval_seconds": "Check every", "history_days": "Keep the measurements for",
		"long_running_seconds":        "A query is long-running after",
		"transaction_id_age":          "Transactions since the last clean-up",
		"idle_in_transaction_seconds": "Transaction left open", "connections_percent": "Connections in use",
		"invalid_indexes": "Broken indexes", "dead_tuple_percent": "Deleted rows that still use space",
		"drift_objects": "Differences from the migrations",
	},
	"approval_queue_alert": {
		keyEnabled: "Tell people when approvals wait", "pending_threshold": "Requests waiting",
		"oldest_pending_days": "The oldest has waited", "cooldown_hours": "Tell them again after",
	},
	"review_queue_alert": {
		keyEnabled: "Tell people when insights wait", "pending_threshold": "Insights waiting",
		"oldest_pending_days": "The oldest has waited", "cooldown_hours": "Tell them again after",
	},
	"connection_auth_alert": {
		keyEnabled: "Tell people when a connection is signed out", "escalate_after_hours": "Tell more people after",
	},
	"storage": {
		"database_limit_bytes": "The database may grow to", "budgets": "Budgets for buckets",
		"seaweedfs": "Disks of the file storage", "history_days": "Keep the measurements for",
		"used_percent": "Room that is used", "days_left": "Days until it is full",
	},
	"webhook_alert": {
		"spool_fill_percent": "Buffer that is used", "spool_age_percent": "Longest wait",
		"drain_failures": "Failed attempts in a row", "drain_failing_minutes": "Moving events fails for",
		"not_reporting_seconds":     "A server with waiting events does not report for",
		"spool_volume_free_percent": "Free room on the disk", "defaults": "Levels for every source",
		"sources": "Sources with their own levels",
	},
	"maps": {
		keyEnabled: "Show streets on maps", "s3_connection": "Kept in", "bucket": "Bucket", "max_zoom": "Detail",
		"source_url": "Map data", "allowed_origins": "Other websites that may show these maps",
	},
	"sites": {
		"pages_domain": "Pages domain", "max_release_files": "Most files in a release", "max_file_bytes": "Largest file",
		"max_release_bytes": "Largest release", "crawl_max_pages": "Most pages when a website is copied",
		"crawl_max_bytes": "Largest copy of a website", "releases_keep": "Releases to keep",
		"releases_mode": "Older releases", "traffic_enabled": "Count requests",
		"traffic_minute_hours":   "Keep the figures of each minute for",
		"traffic_hour_days":      "Keep the figures of each hour for",
		"identity_private_cidrs": "Private address ranges", "dns_instructions": "Instructions for adding a domain",
		"domain_addresses": "Addresses that domains of sites point to",
		"domain_target":    "Name that domains of sites point to",
	},
	"portal_embeds": {"hosts": "Websites"},
	"resources": {
		"zip_max_bytes": "Largest folder download", "max_upload_bytes": "Largest file",
		"extract_max_members": "Most files in an archive", "extract_max_member_bytes": "Largest file in an archive",
		"extract_max_total_bytes": "All files of an archive together",
	},
	"file_scan": {
		keyEnabled: "Scan files for viruses",
		"address":  "Address of the ClamAV server", "timeout_seconds": "Wait for an answer",
		"max_bytes": "Largest file that is scanned",
	},
	keyPersonas:       {"combine": "The person gets"},
	"access_requests": {"reveal_names": "Show the name of the item", "expire_days": "A request ends after"},
	"draft_limits":    {keyPersonas: "Personas that may test for longer"},
	keyCatalog:        {"scan_interval": "How often it runs", "exclusions": "What is left out"},
	"attribute_group/": {
		"label": wordName, Description: "What it is for", "kinds": "Where it can be used", "every_project": "Add it to every project",
		"visibility": "Who sees new attributes in it", "attributes": "Attributes", "position": "The order of the groups",
	},
	"bot_check/": {
		"provider": "Kind", "site_key": "Site key", "secret_name": "Secret key", "difficulty": "How hard",
		"max_difficulty": "Hardest level", "rate_threshold": "Gets harder after",
		"challenge_ttl_seconds": "Time to send the answer",
	},
	"channel/": {
		"kind": "Kind", keyEnabled: "Turned on", Description: "What it is for", "connection": "API connection",
		"target": "Channel there", "recipients": "Addresses", "mode": "When",
		"repeat_after_seconds": "Hold back the same alert for", "max_per_hour": "Most messages in an hour",
		"format": "What is sent", "delivery_list": "Who gets each message", "reply_to": "Replies go to",
	},
	"integration/": {"script_id": "Automation", "interval_seconds": "Run it at least"},
}

// common are the fields of a setting that say the same in every section.
var common = map[string]string{"recipients": told}

// ofPersona are a persona's fields.
var ofPersona = map[string]string{
	"display_name": wordName, Description: wordDescription, "roles": "Roles", "tools_allow": "Tools", "tools_deny": "Tools",
	"connections_allow": "Connections", "connections_deny": "Connections", "api_routes": "API endpoints",
	"context": "Description and instructions for assistants", "priority": "Order", "service_account": "For programs",
	"portal": "Portal access", "external": "For people outside the company", "allow_sharing": "Can share what they own",
	"message_people": "Can message people",
}

// ofConnection are the fields of every kind of connection.
var ofConnection = byName([][2]string{
	{"connection_name", wordName},
	{Description, wordDescription},
	{"read_only", "Only reading"},
	{"timeout", "Longest wait for an answer"},
	{"host", "Host"},
	{"port", "Port"},
	{"user", wordUser},
	{"username", wordUser},
	{"password", "Password"},
	{"credential", "Token, key or password"},
	{keyCatalog, "Catalog"},
	{"schema", "Schema"},
	{"ssl", wordEncryption},
	{"ssl_verify", "Check the certificate"},
	{"standalone", "Takes nothing from the default connection"},
	{"default_limit", "Rows, when a query sets no limit"},
	{"max_limit", "Most rows in one answer"},
	{"scratch", "Scratch tables"},
	{"elicitation", "Ask before a large query"},
	{"progress_enabled", "Report progress"},
	{"access_key_id", "Access key ID"},
	{"secret_access_key", "Secret access key"},
	{"session_token", "Session token"},
	{"bucket_prefix", "Only buckets that start with"},
	{"disable_ssl", wordEncryption},
	{"endpoint", wordAddress},
	{"max_get_size", "Largest file that is read"},
	{"max_put_size", "Largest file that is written"},
	{"profile", "Profile"},
	{"public_endpoint", "Address for browsers"},
	{"region", "Region"},
	{"use_path_style", "The name of the bucket is part of the path"},
	{"auth_mode", "Signs in with"},
	{"call_timeout", "Longest wait for an answer"},
	{"connect_timeout", "Longest wait to connect"},
	{"oauth", "OAuth"},
	{"oauth_authorization_url", "Page to sign in on"},
	{"oauth_client_id", "Client ID"},
	{"oauth_client_secret", "Client secret"},
	{"oauth_endpoint_auth_style", "The client secret is sent"},
	{"oauth_grant", "The other system gives"},
	{"oauth_pkce", "Protect the sign-in with PKCE"},
	{"oauth_prompt", "When someone signs in"},
	{"oauth_registration", wordOAuthApp},
	{"oauth_registration_access_token", wordOAuthApp},
	{"oauth_registration_details", wordOAuthApp},
	{"oauth_scope", "Rights to ask for"},
	{"oauth_scope_placement", "The rights are written"},
	{"oauth_token_url", "Token address"},
	{"oauth_token_lifetime", "An access token works for"},
	{"oauth2_refresh_max_lifetime", "A sign-in lasts at most"},
	{"oauth_username", wordUser},
	{"oauth_password", "Password"},
	{"tls_ca_bundle_pem", "Certificates to trust"},
	{"trace_propagation", "Send the trace of a call"},
	{"trust_level", "Trust"},
	{"additional_hosts", "Other hosts of the same company"},
	{"api_key_header", "Name of the header"},
	{"api_key_param", "Name in the address"},
	{"api_key_placement", "Sent in"},
	{"base_url", wordAddress},
	{"endpoint_url", wordAddress},
	{"catalog_id", "API catalog"},
	{"fill_secrets", "Stored secrets in calls"},
	{"handler", "Handler"},
	{"google_service_account_json", "Key file"},
	{"google_service_account_secret", "Key file from a stored secret"},
	{"hmac_algorithm", "Method"},
	{"hmac_encoding", "The signature is written in"},
	{"hmac_header_format", "Whole text of the header"},
	{"hmac_id_header", "Header with the ID"},
	{"hmac_prefix", "Text before the signature"},
	{"hmac_preset", "Sign as this system does"},
	{"hmac_signature_header", "Header with the signature"},
	{"hmac_signed", "What is signed"},
	{"hmac_timestamp_header", "Header with the time"},
	{"hmac_timestamp_unit", "The time is in"},
	{"identity_passthrough", "Say who calls"},
	{"jwt_algorithm", "Signed with"},
	{"jwt_audience", "Audience"},
	{"jwt_client_secret", "Shared secret"},
	{"jwt_issued_at_skew", "Start it earlier by"},
	{"jwt_issuer", "Issuer"},
	{"jwt_key_id", "Key ID"},
	{"jwt_private_key_pem", "Private key"},
	{"jwt_subject", "Subject"},
	{"jwt_token_lifetime", "A token works for"},
	{"keep_call_arguments", "Keep what is sent"},
	{"max_concurrent_calls", "Calls at the same time"},
	{"max_file_mb", "Largest file that is sent"},
	{"max_response_bytes", "Largest answer"},
	{"mtls_client_cert_pem", "Certificate"},
	{"mtls_client_key_pem", "Private key of the certificate"},
	{"path_secret", "Secret part of the address"},
	{"self_dispatch", "Calls to this portal"},
	{"session_capture", "Place of the token"},
	{"session_expired_marker", "Text that says the session ended"},
	{"session_expired_statuses", "Answers that say the session ended"},
	{"session_login_body", "Text that is sent to sign in"},
	{"session_login_content_type", "Form of the text"},
	{"session_login_headers", "Headers of the sign-in"},
	{"session_login_method", "Method of the sign-in"},
	{"session_login_secret", "Secret of the sign-in"},
	{"session_login_url", "Sign-in address"},
	{"session_logout_method", "Method of the sign-out"},
	{"session_logout_url", "Sign-out address"},
	{"session_token_header", "Header"},
	{"session_token_prefix", "Text before the token"},
	{"session_token_source", "Place of the token"},
	{"session_ttl", "A session works for"},
	{"static_headers", "Headers"},
	{"max_query_depth", "Most levels in a query"},
	{"namespace_depth", "Most parts in the name of an operation"},
	{"schema_validation", "When a query does not fit the schema"},
	{"database", "Database"},
	{"sslmode", wordEncryption},
	{"max_conns", "Most connections at the same time"},
	{"statement_timeout", "Longest query"},
	{"max_rows", "Most rows in one result"},
	{"iter_max_rows", "Most rows read in parts"},
	{"copy_max_rows", "Most rows in one load"},
	{"copy_max_bytes", "Largest load"},
	{"statement_cache", "Keep prepared queries"},
	{"pool_wait_timeout", "Longest wait for a free connection"},
	{"transaction_idle_timeout", "Longest pause in a transaction"},
	{"schema_apply_personas", "Who may apply migrations"},
	{"schema_ledger", "Table of applied migrations"},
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
		if start, _, ok := strings.Cut(key, "/"); ok {
			return ofSection[start+"/"]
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
