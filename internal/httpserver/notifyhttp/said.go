package notifyhttp

// saidIn is what a search of the Inbox reads of a row: what its sentence
// names, its message, the automation that sent it, its channel, and the words
// of the sentence.
var saidIn = []string{
	"n.payload->>'actor'", "n.payload->>'item_title'", "n.payload->>'message'", "n.payload->>'persona'", "n.payload->>'status'",
	"n.payload#>>'{document,title}'", "n.payload#>>'{document,body}'", "n.payload#>>'{people,automation}'", "n.payload#>>'{people,sender_name}'",
	"n.payload#>>'{connection,name}'", "n.channel", "n.payload->>'repeats'", "n.payload#>>'{review,pending}'",
	"u.first_name", "u.last_name", sentence,
}

// sentence is the words each kind is told in (notifyrender.Subject), then the
// ones it was told in before #3531, which a reader may remember from an email:
// a search finds a row by either. TestSearchFindsEverySentence fails on a
// sentence that is missing here. A question mark is chr(63), because one in
// the text would be read as a parameter.
const sentence = `CASE n.payload->>'kind'
	WHEN 'asset' THEN 'shared the asset with you'
	WHEN 'collection' THEN 'shared the collection with you'
	WHEN 'prompt' THEN 'shared the prompt with you'
	WHEN 'resource' THEN 'shared the resource with you file'
	WHEN 'site' THEN 'shared the site with you'
	WHEN 'comment' THEN 'commented on'
	WHEN 'feedback' THEN 'left feedback on'
	WHEN 'mention' THEN 'mentioned you on'
	WHEN 'feedback_received' THEN 'We got your feedback: was received'
	WHEN 'thread_status' THEN CASE WHEN n.payload->>'yours' = 'true' THEN 'your' ELSE 'the' END || ' feedback on: ' ||
		CASE n.payload->>'status'
			WHEN 'resolved' THEN 'Resolved:'
			WHEN 'open' THEN 'Open again: reopened'
			WHEN 'wont_fix' THEN 'Won’t fix: Won''t fix: marked'
			WHEN 'answered' THEN 'Answered: marked'
			WHEN 'acknowledged' THEN 'Acknowledged: marked'
			ELSE 'Changed: the status of' END
	WHEN 'validation_request' THEN 'Is it solved' || chr(63) || ' Your feedback on asks you to validate'
	WHEN 'validation_answer' THEN CASE n.payload->>'status' WHEN 'disputed' THEN 'Not solved: ' ELSE 'Solved: ' END || 'the feedback on'
	WHEN 'approval_request' THEN 'needs your approval: asked for approval of'
	WHEN 'approval_decision' THEN 'decided your request for approval of ' || CASE n.payload->>'status'
			WHEN 'approved' THEN 'Approved:'
			WHEN 'denied' THEN 'Not approved:'
			WHEN 'expired' THEN 'Nobody answered:'
			ELSE 'Answered:' END
	WHEN 'approval_queue' THEN 'requests wait waits for an answer waiting for a decision in Approvals'
	WHEN 'access_request' THEN CASE n.payload->>'access' WHEN 'editor' THEN 'wants to change' ELSE 'wants to open' END || ' asked for access to'
	WHEN 'access_decision' THEN 'answered your request for access to ' || CASE n.payload->>'status'
			WHEN 'approved' THEN 'Yes: you can open'
			WHEN 'declined' THEN 'No: you cannot open'
			WHEN 'pending' THEN 'Waiting again: your request to open'
			ELSE 'Answered: your request to open' END
	WHEN 'review_queue' THEN 'insights wait waits waiting for awaiting review in the knowledge queue'
	WHEN 'insight_decision' THEN CASE n.payload->>'status'
			WHEN 'approved' THEN 'Approved: '
			WHEN 'declined' THEN 'Not approved: '
			ELSE 'Outdated: ' END || 'your insight'
	WHEN 'verification_expiring' THEN 'Verify again soon: before the verification of expires soon'
	WHEN 'asset_gone' THEN 'Something was deleted that uses'
	WHEN 'address_added' THEN 'An address was added to your account'
	WHEN 'vendor_library_untrusted' THEN cardinality(string_to_array(n.payload->>'message', ', ')) || ' of your automations use uses a library that is no longer trusted: the catalog'
	WHEN 'script_run' THEN 'scheduled automation run ' || CASE
			WHEN n.payload->'recovery' IS NOT NULL THEN 'Works again: recovered'
			WHEN n.payload->>'cause' = 'refused' THEN 'Did not run: failed'
			ELSE 'Failed: times in a row:' END
	WHEN 'connection_auth' THEN CASE
			WHEN n.payload#>>'{connection,signed_assertion}' = 'true' THEN 'Not working: the connection cannot get an access token'
			WHEN n.payload#>>'{connection,escalated}' = 'true' THEN 'Still not working: the connection is still unauthorized'
			ELSE 'Sign in again: before: the connection needs to be reauthorized' END || ' sign-in'
	WHEN 'message' THEN 'sent you'
	ELSE CASE n.category WHEN 'share' THEN 'shared with you' ELSE '' END END`
