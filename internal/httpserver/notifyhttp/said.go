package notifyhttp

import "github.com/txn2/mcp-data-platform/internal/listquery"

// saidIn is what a search of the Inbox reads of a row: what its sentence
// names, its message, the automation that sent it, its channel, and the words
// of the sentence.
var saidIn = []string{
	"n.payload->>'item_title'", "n.payload->>'message'", "n.payload->>'persona'", "n.payload->>'status'",
	"n.payload#>>'{document,title}'", "n.payload#>>'{document,body}'", "n.payload#>>'{people,automation}'", "n.payload#>>'{people,sender_name}'",
	"n.payload#>>'{connection,name}'", "n.channel", "n.payload->>'repeats'", "n.payload#>>'{review,pending}'", "n.payload#>>'{budget,reference}'",
	"n.payload#>>'{assigned,reference}'", "n.payload#>>'{assigned,project}'",
	sentence,
}

// did is who the row tells of.
var did = []listquery.Owner{{Address: "n.payload->>'actor'", Name: "concat_ws(' ', u.first_name, u.last_name)"}}

// sentence is the words each kind is told in (notifyrender.Subject), then the
// ones it was told in before #3531, which a reader may remember from an email:
// a search finds a row by either. TestSearchFindsEverySentence fails on a
// sentence that is missing here. A question mark would be read as a parameter:
// write it as chr(63).
const sentence = `CASE n.payload->>'kind'
	WHEN 'asset' THEN 'shared the asset with you'
	WHEN 'collection' THEN 'shared the collection with you'
	WHEN 'prompt' THEN 'shared the prompt with you'
	WHEN 'resource' THEN 'shared the resource with you file'
	WHEN 'site' THEN 'shared the site with you'
	WHEN 'comment' THEN 'commented on'
	WHEN 'feedback' THEN 'left feedback on'
	WHEN 'mention' THEN 'mentioned you on'
	WHEN 'feedback_received' THEN 'Your feedback was received:'
	WHEN 'thread_status' THEN CASE WHEN n.payload->>'yours' = 'true' THEN 'your' ELSE 'the' END || ' feedback on: ' ||
		CASE n.payload->>'status'
			WHEN 'resolved' THEN 'Resolved:'
			WHEN 'open' THEN 'Reopened:'
			WHEN 'wont_fix' THEN 'Won’t fix: Won''t fix: marked'
			WHEN 'answered' THEN 'Answered: marked'
			WHEN 'acknowledged' THEN 'Acknowledged: marked'
			ELSE 'Updated: changed the status of' END
	WHEN 'validation_request' THEN 'Please confirm: your feedback on asks you to validate'
	WHEN 'validation_answer' THEN CASE n.payload->>'status' WHEN 'disputed' THEN 'Not resolved: ' ELSE 'Confirmed as resolved: ' END || 'feedback on'
	WHEN 'approval_request' THEN 'requests your approval: asked for approval of'
	WHEN 'approval_decision' THEN 'decided your request for approval of ' || CASE n.payload->>'status'
			WHEN 'approved' THEN 'Approved:'
			WHEN 'denied' THEN 'Declined:'
			WHEN 'expired' THEN 'Expired:'
			ELSE 'Update:' END
	WHEN 'request_handed' THEN 'handed you a request:'
	WHEN 'request_reminder' THEN 'Reminder:'
	WHEN 'approval_queue' THEN 'requests waiting for a decision in Approvals'
	WHEN 'access_request' THEN CASE n.payload->>'access' WHEN 'editor' THEN 'requests edit access to' ELSE 'requests access to' END || ' asked for'
	WHEN 'access_decision' THEN 'answered your request for access to ' || CASE n.payload->>'status'
			WHEN 'approved' THEN 'Access granted:'
			WHEN 'declined' THEN 'Access declined:'
			WHEN 'pending' THEN 'Pending again: your request for'
			ELSE 'Update: your request for' END
	WHEN 'review_queue' THEN 'insights waiting for awaiting review in the knowledge queue'
	WHEN 'insight_decision' THEN CASE n.payload->>'status'
			WHEN 'approved' THEN 'Approved: '
			WHEN 'declined' THEN 'Declined: '
			ELSE 'Outdated: ' END || 'your insight'
	WHEN 'verification_expiring' THEN 'Verification expires soon: on the verification of'
	WHEN 'asset_gone' THEN 'An item used by was deleted'
	WHEN 'address_added' THEN 'An address was added to your account'
	WHEN 'vendor_library_untrusted' THEN cardinality(string_to_array(n.payload->>'message', ', ')) || ' of your automations use uses a library that is no longer trusted: the catalog'
	WHEN 'script_run' THEN 'scheduled automation run ' || CASE
			WHEN n.payload->'recovery' IS NOT NULL THEN 'Resolved: recovered'
			WHEN n.payload->>'cause' = 'refused' THEN 'Did not run: failed'
			ELSE 'Failed: times in a row:' END
	WHEN 'connection_auth' THEN CASE
			WHEN n.payload#>>'{connection,signed_assertion}' = 'true' THEN 'Access refused for the connection cannot get an access token'
			WHEN n.payload#>>'{connection,escalated}' = 'true' THEN 'Reminder: sign in again to the connection is still unauthorized'
			ELSE 'Sign in again to the connection before to keep needs to be reauthorized' END || ' sign-in'
	WHEN 'message' THEN 'sent you'
	WHEN 'assigned' THEN 'assigned ' || CASE WHEN jsonb_array_length(n.payload#>'{assigned,items}') > 1
			THEN jsonb_array_length(n.payload#>'{assigned,items}') || ' work items ' ELSE '' END || 'to you'
	WHEN 'chat' THEN CASE WHEN n.payload#>>'{chat,named}' = 'true' THEN 'mentioned you in' ELSE 'wrote to you in' END || ' a the chat of with you'
	WHEN 'budget' THEN CASE n.payload#>>'{about,kind}' WHEN 'epic' THEN 'The epic ' ELSE '' END || 'has ' || CASE
			WHEN n.payload#>>'{budget,goal}' = 'true' THEN 'reached ' || (n.payload#>>'{budget,percent}') || '% of its goal for ' || (n.payload#>>'{budget,of}')
			ELSE 'used ' || (n.payload#>>'{budget,percent}') || '% of its ' || (n.payload#>>'{budget,of}') || ' budget' END
	ELSE CASE n.category WHEN 'share' THEN 'shared with you' ELSE '' END END`
