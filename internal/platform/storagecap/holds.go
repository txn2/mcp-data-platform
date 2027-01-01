package storagecap

import "strings"

// forSearch is what the tables are for that search reads.
const forSearch = "Search index"

// holds says in a few words what a table is for, by how its name begins. The
// longest beginning that fits is the one that counts, so the order here does
// not matter. TestHolds asks for a line for every table a migration makes.
var holds = map[string]string{
	"access_requests":           "Access requests",
	"alert_conditions":          "Alerts",
	"api_":                      "API catalogs",
	"api_keys":                  "API keys",
	"apigateway_":               "Connection sign-ins",
	"appdb_":                    "Application databases",
	"application":               "Applications",
	"approval_requests":         "Approvals",
	"attribute":                 "Attributes",
	"audit_":                    "Audit events",
	"bot_check":                 "Bot protection",
	"call_handler":              "Call handlers",
	"call_record":               "Saved calls",
	"call_tasks":                "Long-running calls",
	"catalog_":                  "Data catalog",
	"chat":                      "Chats",
	"config_":                   "Settings and Change log",
	"connection_":               "Connections",
	"content_producers":         "File sources",
	"deleted_projects":          "Projects",
	"desktop_":                  "Desktop app sign-ins",
	"external_":                 "External users",
	"feedback_":                 "Feedback requests",
	"file_api_keys":             "API keys",
	"file_key":                  "File links",
	"form_":                     "Forms",
	"gateway_":                  "Connections",
	"graphql_":                  "GraphQL connections",
	"home_arrangements":         "How people arranged Home",
	"identity_":                 "Sign-in identities",
	"index_jobs":                "Search indexing queue",
	"integration_":              "Data from integrations",
	"item_attribute":            "Attributes",
	"knowledge_":                "Knowledge",
	"list_views":                "Saved views",
	"map_regions":               "Maps",
	"memory_records":            "Memory",
	"notification":              "Notifications",
	"oauth_":                    "OAuth clients and sign-ins",
	"page_handoffs":             "Site sign-ins",
	"persona_definitions":       "Personas",
	"platform_":                 "Settings",
	"platform_feedback":         "Platform feedback",
	"portal_asset":              "Assets",
	"portal_asset_versions":     "Asset versions",
	"portal_collection":         "Collections",
	"portal_duplicate":          "Memory",
	"portal_favorites":          "Favorites",
	"portal_here":               "Who has the portal open",
	"portal_knowledge_page":     "Knowledge pages",
	"portal_opens":              "Recently opened items",
	"portal_page_follows":       "Who follows an item",
	"portal_servers":            "Platform instances",
	"portal_share":              "Shared items",
	"portal_thread":             "Feedback and comments",
	"portal_view":               "Dashboards",
	"project":                   "Projects",
	"prompt":                    "Prompts",
	"releases_run":              "Release history",
	"resource":                  "Resources",
	"review_alert":              "Alerts",
	"schema_migrations":         "Database migrations",
	"script":                    "Automations",
	"script_runs":               "Automation runs",
	"script_run_files":          "Automation runs",
	"script_state":              "Automation state",
	"search_gate":               "Assistant sessions",
	"sessions":                  "Assistant sessions",
	"site":                      "Sites",
	"site_traffic":              "Site traffic",
	"storage_":                  "Storage measurements",
	"table_registrations":       "Tables from files",
	"thumbnail_sweeps":          "Previews",
	"tool_embeddings":           forSearch,
	"undo_steps":                "Undo history",
	"user":                      "Users",
	"vendor_automations":        "Provider automations",
	"waiting_":                  "Who a request waits on",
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
