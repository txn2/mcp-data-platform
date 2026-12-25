package storagecap

import "strings"

// forSearch is what the tables are for that search reads.
const forSearch = "What search needs"

// holds says in a few words what a table is for, by how its name begins. The
// longest beginning that fits is the one that counts, so the order here does
// not matter. TestHolds asks for a line for every table a migration makes.
var holds = map[string]string{
	"access_requests":           "Requests for access",
	"alert_conditions":          "Alerts",
	"api_":                      "API catalogs",
	"api_keys":                  "API keys",
	"apigateway_":               "Sign-ins of connections",
	"appdb_":                    "Databases of applications",
	"application":               "Applications",
	"approval_requests":         "Requests for approval",
	"attribute":                 "Attributes",
	"audit_":                    "The record of events",
	"bot_check":                 "Bot checks",
	"call_handler":              "Automations that answer calls",
	"call_record":               "Calls that can be used again",
	"call_tasks":                "Calls that take long",
	"catalog_":                  "The data catalog",
	"config_":                   "Settings and the Change log",
	"connection_":               "Connections",
	"content_producers":         "What made each file",
	"deleted_projects":          "Projects",
	"external_":                 "People from outside",
	"feedback_":                 "Requests for feedback",
	"file_api_keys":             "API keys",
	"file_key":                  "Links to files",
	"form_":                     "Forms",
	"gateway_":                  "Connections",
	"graphql_":                  "GraphQL connections",
	"identity_":                 "People who can sign in",
	"index_jobs":                "Work that search still has to do",
	"integration_":              "What came from other systems",
	"item_attribute":            "Attributes",
	"knowledge_":                "Knowledge",
	"list_views":                "Saved views",
	"map_regions":               "Maps",
	"memory_records":            "Memory",
	"notification":              "Messages",
	"oauth_":                    "Sign-ins of programs",
	"page_handoffs":             "Sign-ins to sites",
	"persona_definitions":       "Personas",
	"platform_":                 "Settings",
	"platform_feedback":         "Platform feedback",
	"portal_asset":              "Assets",
	"portal_asset_versions":     "Versions of assets",
	"portal_collection":         "Collections",
	"portal_duplicate":          "Memory",
	"portal_favorites":          "Favorites",
	"portal_knowledge_page":     "Knowledge pages",
	"portal_opens":              "What people opened",
	"portal_servers":            "The copies of the platform",
	"portal_share":              "What was shared",
	"portal_thread":             "Feedback and comments",
	"portal_view":               "Dashboards",
	"project":                   "Projects",
	"prompt":                    "Prompts",
	"releases_run":              "Which releases ran here",
	"resource":                  "Resources",
	"review_alert":              "Alerts",
	"schema_migrations":         "Which changes of the database were made",
	"script":                    "Automations",
	"script_runs":               "Runs of automations",
	"script_run_files":          "Runs of automations",
	"script_state":              "What automations remember",
	"search_gate":               "Sessions of assistants",
	"sessions":                  "Sessions of assistants",
	"site":                      "Sites",
	"site_traffic":              "Visits to sites",
	"storage_":                  "What this page shows",
	"table_registrations":       "Files that can be queried",
	"thumbnail_sweeps":          "Previews",
	"tool_embeddings":           forSearch,
	"undo_steps":                "What can be undone",
	"user":                      "People",
	"vendor_automations":        "Automations from vendors",
	"webhook_":                  "Webhooks",
	"embed_":                    forSearch,
	"portal_knowledge_page_emb": forSearch,
	"script_embedding":          forSearch,
}

// Holds is what a table is for, empty for one the platform did not make.
func Holds(table string) string {
	word, length := "", 0
	for start, text := range holds {
		if len(start) > length && strings.HasPrefix(table, start) {
			word, length = text, len(start)
		}
	}
	return word
}
