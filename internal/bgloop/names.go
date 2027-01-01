package bgloop

// Loop names. Every loop the platform runs is named here, which is what
// bounds the loop label on the background series: a name is added beside the
// loop that uses it, never built from data. Two additions are derived from
// names here and stay bounded with them: a retention sweep reports under
// Retention + "_" + its sweep name (internal/platform/retention declares the
// sweeps), and a LISTEN connection under Listen* below.
const (
	// Request-path state the platform keeps in memory, swept on a timer.
	NameSessionGateCleanup       = "session_gate_cleanup"
	NameSessionEnrichmentCleanup = "session_enrichment_cleanup"
	NameSessionErrorsCleanup     = "session_errors_cleanup"
	NameSearchGateCleanup        = "search_gate_cleanup"
	NameSchemaGateCleanup        = "schema_gate_cleanup"
	NamePKCECleanup              = "pkce_cleanup"
	NameSessionCleanup           = "session_cleanup"
	NameOAuthCleanup             = "oauth_cleanup"
	NameOAuthStoreCleanup        = "oauth_store_cleanup"

	// Retention and maintenance sweeps.
	NameAuditMaintenance  = "audit_maintenance"
	NameAuthEventsPrune   = "authevents_prune"
	NameCallCatalogSweep  = "call_catalog_sweep"
	NameIndexJobRetention = "indexjob_retention"
	NameRetention         = "retention"

	// Capacity: the table sampler, the shared bucket-usage flush and the
	// full bucket listing (internal/platform/capacity).
	NameCapacityTables    = "capacity_tables"
	NameStorageUsageFlush = "storage_usage_flush"
	NameStorageScan       = "storage_scan"
	// NameStorageHistory samples each store's usage and capacity, keeps the
	// history and evaluates the storage alerts (internal/platform/storagecap).
	NameStorageHistory = "storage_history"
	// NameAppDBHealth samples each application database's health and drift,
	// keeps the history and evaluates their alerts (internal/appdbwatch).
	NameAppDBHealth = "appdb_health"

	// Queue workers and their sub-loops.
	NameIndexJobWorker     = "indexjob_worker"
	NameIndexJobHeartbeat  = "indexjob_heartbeat"
	NameIndexJobReaper     = "indexjob_reaper"
	NameIndexJobReconciler = "indexjob_reconciler"
	NameIndexJob           = "indexjob"
	// NamePeopleReload reloads who is managed, aliased or refused
	// (internal/platform/people), on a notification and on a poll.
	NamePeopleReload    = "people_reload"
	NameNotifyWorker    = "notification_worker"
	NameNotifyDelivery  = "notification_delivery"
	NameScriptScheduler = "script_scheduler"
	NameScriptWorker    = "script_worker"
	NameScriptShed      = "script_shed"
	NameScriptRun       = "script_run"
	NameScriptProgress  = "script_progress"
	// NameScriptPlans moves on the runs whose plans were decided, expires the
	// ones nobody decided, and deletes what the ended ones held (#2438).
	NameScriptPlans = "script_plans"
	// NameScriptDataEvents starts a run for each new version of a file a data
	// event handler watches (#2439).
	NameScriptDataEvents = "script_data_events"
	// NameScriptProjectEvents starts a run for what happened in a project, and
	// NameLateWork finds the epics and work items that became late (#3740).
	NameScriptProjectEvents = "script_project_events"
	NameLateWork            = "late_work"
	NameThumbnailWorker     = "thumbnail_worker"
	NameThumbnailRender     = "thumbnail_render"
	NameWebhookCompactor    = "webhook_compactor"
	NameWebhookSegments     = "webhook_segments"
	NameWebhookSegmentWrite = "webhook_segment_write"
	NameWebhookCompaction   = "webhook_compaction"
	NameWebhookRetention    = "webhook_retention"
	NameWebhookViews        = "webhook_views"
	NameWebhookRefresh      = "webhook_source_refresh"
	// NameFormSending notes how a form's sending ended once the database
	// answers again (internal/endpoint/eprun).
	NameFormSending = "form_sending"
	// NameAPISpecRefresh checks the API catalog specs whose scheduled check
	// has come (#2483).
	NameAPISpecRefresh = "api_spec_refresh"
	// NameAPIKnowledgeRefresh checks the API catalogs' vendor knowledge
	// whose scheduled check has come (#2880).
	NameAPIKnowledgeRefresh = "api_knowledge_refresh"
	NameWebhookStats        = "webhook_stats_flush"
	NameWebhookRawWindows   = "webhook_raw_windows"
	NameWebhookSpoolDrain   = "webhook_spool_drain"
	NameWebhookIMAPPoll     = "webhook_imap_poll"
	// NameWebhookPGListen starts and stops the listeners of the postgres
	// webhook sources this replica holds (#2408); NameWebhookPGDeliver is one
	// listener's filing of what it read.
	NameWebhookPGListen     = "webhook_pg_listen"
	NameWebhookPGDeliver    = "webhook_pg_deliver"
	NameWebhookSpoolSegment = "webhook_spool_segment"
	NameMapFetch            = "map_fetch"
	NameMapFetchRegion      = "map_fetch_region"
	NameCatalogScan         = "catalog_scan"
	NameCallTaskHeartbeat   = "call_task_heartbeat"
	NameEndpointRefusals    = "endpoint_refusals_flush"
	NamePortalHere          = "portal_here"
	// NameAppDBTestSweep drops the throwaway databases a dead script test
	// left on an application database's test server (#2407).
	NameAppDBTestSweep = "appdb_test_sweep"

	// Alerts, keepalives and watchers.
	NameConnOAuthRefresh   = "connection_oauth_refresh"
	NameConnectionStates   = "connection_states_flush"
	NameServerList         = "portal_server_list"
	NameRevocationEscalate = "connection_revocation_escalator"
	NameReviewQueueAlert   = "review_queue_alert"
	NameWebhookAlert       = "webhook_alert"
	NameMemoryStaleness    = "memory_staleness"
	NameReloadBus          = "reload_bus"
	// NameSiteHandoffSweep removes used page sign-in codes past their expiry.
	NameSiteHandoffSweep = "site_handoff_sweep"
	// NameSiteTrafficFlush adds a replica's site traffic into the shared
	// rows, and NameSiteTrafficSweep removes rows past their retention
	// (#2647, internal/site/sitetraffic).
	NameSiteTrafficFlush = "site_traffic_flush"
	NameSiteTrafficSweep = "site_traffic_sweep"
	// NameSiteSettingsRefresh reads the sites settings another replica saved.
	NameSiteSettingsRefresh = "site_settings_refresh"
	// NameSiteWatch confirms that a replica has seen every change to what its
	// site gateway holds, and NameSiteChanges takes each one (#2965).
	NameSiteWatch   = "site_watch"
	NameSiteChanges = "site_changes"
	// NameSiteContent renders pages from a site's content folders as they
	// change (#2955).
	NameSiteContent = "site_content"
	// NameSiteReleaseSweep prunes releases past each environment's limit and
	// removes objects no release names (#2602).
	NameSiteReleaseSweep = "site_release_sweep"
	// NameCallHandlerSweep removes tool-call handler counts past the longest
	// window and failures past their week (#2436).
	NameCallHandlerSweep = "call_handler_sweep"
	// NameWatchQueue writes the runs watch handlers are owed (#2635).
	NameWatchQueue = "watch_queue"
	// NameIntegrations applies each integration's finished run and starts the
	// next one it is owed (#2659).
	NameIntegrations = "integrations"
	// NameVerificationReminders tells the person who verified an asset and
	// its owner that the verification expires within a week (#2503).
	NameVerificationReminders = "verification_reminders"
	// NameAssetsGone tells the owners of assets that use an asset which was
	// moved to Trash (#3364).
	NameAssetsGone = "assets_gone"
	// NameRequestReminders reminds people of the requests that wait on them,
	// once each (#3710, internal/portal/holder).
	NameRequestReminders = "request_reminders"
	// NameBudgetNotices tells people that a budget or goal of a project reached
	// a percentage (#3738).
	NameBudgetNotices = "budget_notices"
	// NameStartupHeap writes a heap profile each time the live heap doubles
	// in a starting process's first minutes, when an operator asks (#2721).
	NameStartupHeap = "startup_heap"
	// NameSiteTypechecks runs each replica's queued site type checks, one at
	// a time (#2793).
	NameSiteTypechecks = "site_typechecks"
	// NameSiteCertificates reads the certificate each site domain serves,
	// every 12 hours (#3114).
	NameSiteCertificates = "site_certificates"
	// NameTableConversions records a running CSV-to-Parquet conversion's
	// progress every few seconds, and stops it once nothing waits on it
	// (#3147).
	NameTableConversions = "table_conversions"
	// NameKeysOfFile says which API keys this replica's configuration file
	// has, and ends the access of those no replica's file has any more (#3421).
	NameKeysOfFile = "file_api_keys"
	// NameAuditSessionsFill adds the calls from before the sessions were kept,
	// day by day, and ends when none are left.
	NameAuditSessionsFill = "audit_sessions_fill"

	// Loops within one piece of work, which end with it: they record how far
	// it is, and see that somebody stopped it.
	NameMigrationWait    = "migration_wait"
	NameApplicationJob   = "application_job"
	NameCatalogImportRun = "catalog_import_run"
	NameSiteJob          = "site_job"

	// LISTEN connections (Listen). The two pglisten channels report under
	// "listen_" + their channel name.
	NameListenIndexJobs = "listen_index_jobs"
	NameListenSessions  = "listen_session_broadcast"
	ListenPrefix        = "listen_"
)
