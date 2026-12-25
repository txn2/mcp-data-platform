package apprlist

// Names a request can lack: a script by the name kept on a file request, and
// a site or an application whose row is read through the request.
const (
	scriptName = `COALESCE(s.name, r.file->>'script', 'an automation')`
	siteName   = `COALESCE(st.name, 'a site')`
	appName    = `COALESCE(ap.name, 'an application')`
	envName    = `CASE r.target WHEN 'prod' THEN 'production' ELSE r.target END`
	manyDigits = `'FM999,999,999'`
	// hostOf is the website a redirect goes to: its stamp is
	// redirect:<keeps the path>:<address> (sitestatus.Stamp).
	hostOf = `substring(r.source_sha256 from '://([^/]+)')`
	// issuerOf is the host of the provider an identity request names.
	issuerOf = `COALESCE(substring(r.call_rendering from '://([^/ ]+)'), 'another provider')`
	// moveTo is the version an application move goes to, from the question its
	// request carries (appsvc.Move.Question).
	moveTo = `COALESCE(substring(r.call_rendering from 'promote release ([0-9]+)'), substring(r.call_rendering from 'make release ([0-9]+)'),
		substring(r.call_rendering from 'to release ([0-9]+)'))`
	goesBack = `r.call_rendering LIKE 'An agent asks to roll environment %'`
)

// asks is what a request asks for, in the sentence the list shows, the request's
// page opens with, and the search looks through.
const asks = `CASE r.purpose
	WHEN 'call_allowance' THEN 'Allow ' || to_char(r.calls_asked, ` + manyDigits + `) || ' more “' || COALESCE(NULLIF(r.call_operation, ''), r.call_tool)
		|| CASE r.calls_asked WHEN 1 THEN '” call on ' ELSE '” calls on ' END || r.call_connection
	WHEN 'plan_send' THEN 'Let “' || ` + scriptName + ` || '” make ' || to_char(COALESCE((r.plan->>'calls')::int, 0), ` + manyDigits + `)
		|| CASE r.plan->>'calls' WHEN '1' THEN ' call' ELSE ' calls' END
	WHEN 'file_read' THEN 'Use version ' || r.version || ' of ' || COALESCE(r.file->>'name', 'a file')
	WHEN 'call_handler' THEN 'Let version ' || r.version || ' of “' || ` + scriptName + ` || '” check calls'
	WHEN 'form_public' THEN 'Open version ' || r.version || ' of “' || ` + scriptName + ` || '” to everyone'
	WHEN 'site_promote' THEN 'Put release ' || r.version || ' of “' || ` + siteName + ` || '” on ' || ` + envName + `
	WHEN 'site_public' THEN 'Make “' || ` + siteName + ` || '” public'
	WHEN 'site_redirect' THEN 'Send visitors of “' || ` + siteName + ` || '” to ' || COALESCE(` + hostOf + `, 'another website')
	WHEN 'site_folder' THEN 'Show another folder on “' || ` + siteName + ` || '”'
	WHEN 'site_application' THEN 'Open “' || ` + siteName + ` || '” to everyone who uses “' || ` + appName + ` || '”'
	WHEN 'application_identity' THEN 'Sign people in to “' || ` + appName + ` || '” through ' || ` + issuerOf + `
	WHEN 'application_release' THEN CASE WHEN ` + goesBack + `
		THEN 'Go back to ' || COALESCE('version ' || ` + moveTo + `, 'the previous version') || ' of “' || ` + appName + ` || '” on ' || ` + envName + `
		ELSE 'Release ' || COALESCE('version ' || ` + moveTo + `, 'a new version') || ' of “' || ` + appName + ` || '” to ' || ` + envName + ` END
	WHEN 'application_rename' THEN 'Rename “' || r.call_rendering || '” to “' || r.target || '”'
	WHEN 'script_rename' THEN 'Rename “' || r.call_rendering || '” to “' || r.target || '”'
	ELSE r.purpose END`

// kind is a request's type.
const kind = `CASE r.purpose
	WHEN 'call_allowance' THEN '` + TypeCall + `' WHEN 'plan_send' THEN '` + TypePlan + `' WHEN 'file_read' THEN '` + TypeFile + `'
	WHEN 'call_handler' THEN '` + TypeHandler + `' WHEN 'form_public' THEN '` + TypeForm + `' WHEN 'site_promote' THEN '` + TypeRelease + `'
	WHEN 'application_rename' THEN '` + TypeRename + `' WHEN 'script_rename' THEN '` + TypeRename + `' ELSE r.purpose END`

// typeOrder orders by the name a type is shown by.
const typeOrder = `array_position(ARRAY['` + TypeMove + `', '` + TypeIdentity + `', '` + TypePlan + `', '` + TypeCall + `', '` + TypeFile + `', '` +
	TypeRename + `', '` + TypeForm + `', '` + TypePublic + `', '` + TypeHandler + `', '` + TypeFolder + `', '` + TypeRedirect + `', '` +
	TypeRelease + `', '` + TypeApplication + `'], ` + kind + `)`
