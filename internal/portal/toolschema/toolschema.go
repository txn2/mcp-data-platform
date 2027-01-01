// Package toolschema holds the JSON schemas of the arguments the portal toolkit's
// tools take: save_asset, manage_asset, manage_feedback, manage_table and
// manage_resource. The toolkit registers each tool with its schema; what an
// argument does is the toolkit's.
package toolschema

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/portal/assetcapture"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// withPatchProperties returns base with the shared textpatch grammar merged
// into its properties, so the patch, locate, and navigation arguments are
// literally the same schema every tool that adopts the grammar advertises.
//
// It panics on a malformed base schema or a name the base already defines, both
// build-time authoring errors: the schemas are package-level constants, so a
// failure here means the binary would advertise a broken or divergent tool.
func withPatchProperties(base json.RawMessage, more ...func(props map[string]any)) json.RawMessage {
	return withProperties(base, append([]func(map[string]any){textpatch.AddProperties}, more...)...)
}

// withProperties is base with the properties each of more adds. It panics on
// a base that is no schema with properties, a build-time authoring error.
func withProperties(base json.RawMessage, more ...func(props map[string]any)) json.RawMessage {
	var schema map[string]any
	if err := json.Unmarshal(base, &schema); err != nil {
		panic(fmt.Sprintf("portal: a tool schema is not valid JSON: %v", err))
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		panic("portal: a tool schema has no properties object")
	}
	for _, add := range more {
		add(props)
	}
	merged, err := json.Marshal(schema)
	if err != nil {
		panic(fmt.Sprintf("portal: a tool schema does not re-marshal: %v", err))
	}
	return merged
}

// Names is the arguments a schema publishes.
func Names(schema json.RawMessage) []string {
	var parsed struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(schema, &parsed)
	return slices.Sorted(maps.Keys(parsed.Properties))
}

// WithRefCap returns schema with its references property stating limit, in
// maxItems and in the description, so an agent plans its document around the
// number a save will accept (#2021). The cap is a deployment setting, which is
// why the package-level schemas carry the default and each toolkit advertises
// its own.
//
// It panics on a schema with no references array, a build-time authoring
// error in the two schemas it is applied to.
func WithRefCap(schema json.RawMessage, limit int) json.RawMessage {
	var parsed map[string]any
	if err := json.Unmarshal(schema, &parsed); err != nil {
		panic(fmt.Sprintf("portal: asset schema is not valid JSON: %v", err))
	}
	props, _ := parsed["properties"].(map[string]any)
	refs, ok := props["references"].(map[string]any)
	if !ok {
		panic("portal: asset schema has no references property")
	}
	refs["maxItems"] = limit
	desc, _ := refs[schemaDescription].(string)
	refs[schemaDescription] = fmt.Sprintf("%s At most %d references per asset; a declaration above that is refused.", desc, limit)
	out, err := json.Marshal(parsed)
	if err != nil {
		panic(fmt.Sprintf("portal: asset schema does not re-marshal: %v", err))
	}
	return out
}

// SaveAsset is the JSON Schema for the save_asset tool input.
var SaveAsset = json.RawMessage(`{
  "type": "object",
  "required": ["name", "content_type"],
  "additionalProperties": false,
  "properties": {
    "name": {
      "type": "string",
      "description": "Display name for the asset (max 255 chars)",
      "maxLength": 255
    },
    "content": {
      "type": ["string", "object", "array"],
      "description": "The asset content as a string. For a JSON content type it may instead be the JSON object or array itself, stored as its JSON text. Send this or content_ref."
    },
    "content_ref": {
      "type": "string",
      "description": "A managed resource whose text becomes the content, in place of content: mcp:resource:<id>, or its mcp:// URI. The asset gets a copy; a later change to the file does not change it. Use it for a document already stored, or to retry a refused save without sending the document again."
    },
    "content_type": {
      "type": "string",
      "description": "MIME type the asset is stored under, such as text/html, text/markdown, text/csv or application/json. Only text types are taken; any other is refused, and the refusal lists every type that is. Binary files (PDF, images, audio, video) belong in a managed resource. The content-types knowledge page says how each type is drawn."
    },
    "description": {
      "type": "string",
      "description": "Optional description of the asset (max 2000 chars)",
      "maxLength": 2000
    },
    "tags": {
      "type": "array",
      "description": "Optional tags for categorization (max 20 tags, each max 100 chars)",
      "items": {"type": "string", "maxLength": 100},
      "maxItems": 20
    },
    "status": {
      "type": "string",
      "enum": ["draft", "published", "deprecated"],
      "description": "Optional status telling readers how far along the asset is: draft (work in progress), published (finished) or deprecated (kept for reference; say why in status_note, e.g. what replaced it). A status is informational and grants nothing: who can open the asset is decided by ownership and shares alone. Omit it and the asset has no status."
    },
    "status_note": {
      "type": "string",
      "maxLength": 500,
      "description": "Note shown with the status; a deprecated asset shows it to every reader in a banner."
    },
    "sources": {
      "type": "array",
      "description": "The calls this asset was built from, as the call_id (or mcp:call:<id> reference) each query and API invocation returns. Give these when you know exactly which calls produced the content; they replace the default, which is every data call you made since your last save or export in this session. Only your own calls can be cited.",
      "items": {"type": "string"},
      "maxItems": 100
    },
    "references": {
      "type": "array",
      "description": "The files this content loads: a managed resource by its mcp:// URI, another saved asset by its mcp:asset:<id> reference, or a form by mcp:form:<endpoint> (an endpoint whose script defines form_spec and form_submit), framed where it shows: <iframe src=\"mcp:form:contact\" style=\"width:100%;height:640px;border:0\"></iframe>. A form is rendered by the platform in a frame of its own and is handed the query string of the page the asset is opened at; one asset may embed several. A reference loads another file's content into this document; it is not a link. Write the reference itself where the content is loaded (<img src=\"mcp://global/brand/logo.png\">, <link href=\"...\">, fetch(\"mcp:asset:ast_7c1e\"), url(...)) and list it here; every viewing surface rewrites it to a URL serving the file's bytes, and the stored content keeps the reference. A managed resource or form used as a link target (<a href>, a Markdown [text](...) link) is refused: its reference serves bytes and cannot be followed. To link another asset, write mcp:asset:<id> as the link target (<a href=\"mcp:asset:<id>\">, [text](mcp:asset:<id>)) and do not list it here: a link is not a reference, and it grants the reader nothing, since the portal opens the target for each reader with their own access. An anchor with a download attribute (<a href=\"mcp://...\" download>) is not a link: it offers the declared file for the reader to save, and is accepted. A reference the content loads and this list leaves out is reported back as undeclared_references and resolves to nothing. Do not embed a logo, photograph, design element or data table in the markup when it is already a managed resource or an asset. A referenced asset resolves to its CURRENT content on every load, which is how a report reads a data file another job refreshes. Only something you can read may be declared, and declaring it lets everyone this asset is shared with load it through this asset, including anyone holding a public link.",
      "items": {"type": "string"},
      "maxItems": 20
    }
  }
}`)

// ManageAsset is the JSON Schema for the manage_asset tool input: the
// asset and collection arguments below, plus the shared content-editing grammar
// spliced in from pkg/textpatch so it reads identically on manage_prompt.
var ManageAsset = withPatchProperties(manageAssetBase, withProjectFilter, withCapture)

// withCapture adds capture's arguments (#2980).
func withCapture(props map[string]any) {
	props["full_page"] = map[string]any{
		schemaType:        "boolean",
		schemaDescription: fmt.Sprintf("capture: the whole page in place of its first screen. A page longer than %d px comes as several pictures, at most %d, each with the y it starts at. Not with slide, clip or clip_selector.", sitecapture.PartHeight, sitecapture.MaxPictures),
	}
	props["slide"] = map[string]any{
		"oneOf": []any{
			map[string]any{schemaType: "integer", "minimum": 1},
			map[string]any{schemaType: schemaString, "pattern": "^(all|[1-9][0-9]*)$"},
		},
		schemaDescription: fmt.Sprintf("capture of a slide deck: the slide to draw, counted from 1 (default the first), or \"all\" for one picture per slide, at most %d. A page that is no deck is drawn once.", assetcapture.MaxSlides),
	}
	// Capture's screen, clip, picture size and steps (#3029).
	sitecapture.OptionsSchema(props, "capture: ")
	// format is capture's picture format and export's file format (#3001).
	props["format"] = map[string]any{
		schemaType: schemaString, "enum": []string{sitecapture.FormatPNG, sitecapture.FormatJPEG, sitecapture.FormatWebP, ExportHTML, ExportPDF},
		schemaDescription: "capture: the picture's format, png (the default), jpeg or webp. export (required): pdf, printed by the platform with scripts run and declared references inlined (an HTML asset), or html, one self-contained file with every declared reference inlined that opens from disk (an HTML or JSX asset).",
	}
	var resource map[string]any
	_ = json.Unmarshal([]byte(toolkit.ResourceDestinationSchema), &resource)
	resource[schemaDescription] = "export: the managed resource the file is filed as; you must be able to write to the folder. Default: your own library, in exports/, named after the asset with .pdf or .html. capture: also file the one picture there (named after the asset with its format's extension by default); the same address again writes its next version."
	props["resource"] = resource
}

// withProjectFilter adds list's and list_collections' project filter (#2990)
// and the attributes of an update (#3157).
func withProjectFilter(props map[string]any) {
	maps.Copy(props, linkfilter.Properties("update, update_collection", "assets or collections (list, list_collections)"))
}

// withFileText adds the shared editing grammar to manage_resource (#3692), whose
// dry_run is also a folder move's.
func withFileText(props map[string]any) {
	for name, prop := range textpatch.PropertiesMap() {
		if props[name] == nil {
			props[name] = prop
		}
	}
}

// withFileFilter is withProjectFilter for manage_resource.
func withFileFilter(props map[string]any) {
	maps.Copy(props, linkfilter.Properties("update (a file by reference, or a folder by path with no reference)", "files (list)"))
}

// The file formats manage_asset action=export takes (#3001).
const (
	ExportHTML = "html"
	ExportPDF  = "pdf"
)

// Keys of a JSON schema.
const (
	schemaType        = "type"
	schemaItems       = "items"
	schemaDescription = "description"
	// schemaString is the type of a string argument.
	schemaString = "string"
)

// manageAssetBase holds the manage_asset arguments this toolkit owns.
var manageAssetBase = json.RawMessage(`{
  "type": "object",
  "required": ["action"],
  "additionalProperties": false,
  "properties": {
    "action": {
      "type": "string",
      "enum": ["list", "get", "update", "delete", "list_versions", "revert", "search", "provenance", "patch", "locate", "get_content", "outline", "stats", "diff", "share", "list_shares", "revoke_share", "create_collection", "list_collections", "get_collection", "update_collection", "delete_collection", "set_sections", "list_recents", "list_favorites", "list_trash", "restore", "verify", "unverify", "publish_version", "unpublish", "list_views", "run_view", "capture", "export"],
      "description": "Action to perform. Asset actions: list, get, update, delete, list_versions, revert, search, provenance. Content actions: patch, locate, get_content, outline, stats, diff. Sharing actions: share, list_shares, revoke_share. Collection actions: create_collection, list_collections (each collection with its sections and how many items each holds), get_collection, update_collection, delete_collection, set_sections (replaces the whole section list, which is how a collection is filled). Library actions: list_recents, list_favorites, list_trash, restore (asset_id or collection_id). Views: list_views, run_view (view_id, limit, offset). Verified badge: verify (asset_id, optional note and expires_at), unverify (asset_id). Published version: publish_version (asset_id, optional version; the newest when omitted) makes that version the one readers are served while you keep editing, unpublish serves the newest to everyone again. Look at it: capture (asset_id, optional size, slide and version) draws an HTML asset as the portal shows it to you and returns the picture with the files that did not load, a reference the asset does not declare among them; a slide deck draws one slide or each; clip_selector or clip, output_width, format, quality and steps (fill, click, wait_for) draw it cropped, at a width and format, or after acting on it. Share it outside the portal: export (asset_id, format pdf or html, optional version and resource) files the asset as a PDF the platform prints or as one self-contained HTML file, as the portal's PDF and Download buttons make them for you, and returns the managed resource and a short-lived download link; a script reaches it through platform.call. (Human feedback on assets is handled by the separate manage_feedback tool.)"
    },
    "asset_id": {
      "type": "string",
      "description": "Asset ID (required for get, update, delete, list_versions, revert, provenance, share, list_shares, verify, unverify, get_content, outline, locate, stats, diff, patch, capture)."
    },
    "permanent": {
      "type": "boolean",
      "description": "For delete and delete_collection: true deletes for good at once, its content and every version removed from storage, instead of into Trash. It cannot be undone. It also takes an item that is already in Trash. For data that has to be erased, such as personal data."
    },
    "asset_ids": {
      "type": "array",
      "description": "Several assets at once, in place of asset_id (update, delete, share and revoke_share actions; at most 500): an agent tidying a library tags, sets the status of, shares or deletes many assets in one call. Each asset is acted on as its own call would be, with its own permission check, and nothing changes on an asset you may not act on. The result lists applied and skipped, each skipped asset with why; one you cannot open, or that does not exist, reads \"not found or no access\". A bulk update changes name, description, tags, status or retention, never content; a bulk share sends no email.",
      "items": {"type": "string"},
      "minItems": 1,
      "maxItems": 500
    },
    "add_tags": {
      "type": "array",
      "description": "Tags to add (update action) without replacing the ones an asset already carries; a tag it carries in another case keeps the asset's spelling. With asset_ids, added to every asset.",
      "items": {"type": "string"},
      "maxItems": 20
    },
    "remove_tags": {
      "type": "array",
      "description": "Tags to remove (update action), in any case, leaving the asset's other tags. With asset_ids, removed from every asset.",
      "items": {"type": "string"},
      "maxItems": 20
    },
    "status": {
      "type": "string",
      "enum": ["draft", "published", "deprecated", "none"],
      "description": "Set the asset's status (update action): draft, published or deprecated, or none to clear it. Informational only: it grants and removes no access. The owner sets it; get and list return it."
    },
    "status_note": {
      "type": "string",
      "maxLength": 500,
      "description": "Note shown with the status (update action); a deprecated asset shows it to every reader."
    },
    "note": {
      "type": "string",
      "maxLength": 500,
      "description": "What was checked (verify action), shown with the Verified badge."
    },
    "expires_at": {
      "type": "string",
      "description": "When the Verified badge is removed (verify action): a date (2026-12-31, the end of that day in UTC) or an RFC 3339 time. Omit for no expiry. The person who verified and the owner are reminded a week before."
    },
    "recipient": {
      "type": "string",
      "description": "Who to share the asset with (share action): an email address, or a person's name resolved against the platform's user directory. A name that matches nobody, or more than one person, is reported with the candidates and no share is created. Omit it to create a link instead of addressing a person. For revoke_share, in place of share_id: whose own shares of the asset_id or asset_ids end; links stay."
    },
    "persona": {
      "type": "string",
      "description": "Share with a persona instead of a person (share action): everyone whose roles resolve to it when they open the asset. Exclusive with recipient. For revoke_share, in place of share_id: the persona whose own share ends. Each member is told in their Inbox, and by email as their own preferences say, unless notify is false."
    },
    "notify": {
      "type": "boolean",
      "description": "Whether the share's recipient, or each member of its persona, is told (share action). Defaults to true, as in the portal's share dialog; false shares quietly. A link share tells nobody."
    },
    "permission": {
      "type": "string",
      "enum": ["viewer", "editor"],
      "description": "What the recipient of a share may do (share action). Defaults to viewer. Only a share addressed to a person can be an editor; a link is always viewer."
    },
    "access_mode": {
      "type": "string",
      "enum": ["authenticated", "public"],
      "description": "Who a link share admits (share action, when no recipient is named): 'authenticated' (the default) opens for any signed-in platform user and lasts until revoked; 'public' opens for anyone holding the URL without signing in and requires expires_in."
    },
    "expires_in": {
      "type": "string",
      "description": "How long a public link lasts, as a duration ('24h', '30m'). Required for access_mode public and refused for every other share, which ends on revocation rather than on a clock."
    },
    "share_id": {
      "type": "string",
      "description": "Share ID to revoke (required for revoke_share, unless recipient or persona says whose access ends). list_shares shows the shares."
    },
    "content": {
      "type": ["string", "object", "array"],
      "description": "New content (for update action only — replaces S3 object). A string, or for a JSON content type the JSON object or array itself."
    },
    "content_ref": {
      "type": "string",
      "description": "A managed resource whose text becomes the new content, in place of content (update action): mcp:resource:<id>, or its mcp:// URI. The asset gets a copy."
    },
    "max_versions": {
      "type": ["integer", "null"],
      "minimum": 0,
      "description": "How many versions this asset keeps (update action). Omit to leave the setting alone, send null to go back to the deployment default, 0 to keep every version, or N to keep the newest N. Older versions are deleted with their stored content when a new version pushes them past the cap — set this on an asset a scheduled script rewrites, which would otherwise accumulate a version per run forever."
    },
    "name": {
      "type": "string",
      "description": "Name (for update, create_collection, update_collection)"
    },
    "description": {
      "type": "string",
      "description": "Description (for update, create_collection, update_collection)"
    },
    "tags": {
      "type": "array",
      "description": "New tags (update action), or for list and search the tags an asset must carry, every one of them",
      "items": {"type": "string"},
      "maxItems": 20
    },
    "content_type": {
      "type": "string",
      "description": "New content type (update action, only when replacing content; accepts the same types as save_asset, omit it to keep the type the asset already carries), or for list and search the content type an asset must have"
    },
    "scope": {
      "type": "string",
      "enum": ["mine", "shared", "all"],
      "description": "Which assets list and search cover: mine (yours), shared (shared with you by a person, your address or your persona, directly or through a shared collection), or all (both). search defaults to all, list to mine."
    },
    "owners": {
      "type": "array",
      "description": "For list and search: only assets owned by one of these email addresses",
      "items": {"type": "string"},
      "maxItems": 20
    },
    "starred": {
      "type": "boolean",
      "description": "For list and search: only the assets you starred. Combines with scope, owners, tags and content_type."
    },
    "change_summary": {
      "type": "string",
      "description": "Human-readable summary of the change, recorded as the new version's change summary (update and patch actions). Defaults to a generated summary for a patch."
    },
    "sources": {
      "type": "array",
      "description": "The calls behind this edit, as the call_id (or mcp:call:<id> reference) each query and API invocation returns. Recorded as a new provenance capture alongside the ones earlier versions carry (update and patch actions). Omit to capture every data call you made since your last save or export in this session. Only your own calls can be cited.",
      "items": {"type": "string"},
      "maxItems": 100
    },
    "references": {
      "type": "array",
      "description": "The files this content loads: a managed resource by its mcp:// URI, another saved asset by its mcp:asset:<id> reference, or a form by mcp:form:<endpoint>, framed as <iframe src=\"mcp:form:contact\"></iframe> (update and patch actions). A reference loads another file's content into this document; it is not a link. Replaces whatever the asset referenced before: omit it to leave the references alone, pass an empty list to remove them all. Write the reference itself where the content is loaded (<img src>, <link href>, fetch, url()) and list it here; every viewing surface rewrites it to a URL serving the file's bytes, and the stored content keeps the reference. A managed resource or form used as a link target (<a href>, a Markdown [text](...) link) is refused: its reference serves bytes and cannot be followed. To link another asset, write mcp:asset:<id> as the link target (<a href=\"mcp:asset:<id>\">, [text](mcp:asset:<id>)) and do not list it here: a link is not a reference, and it grants the reader nothing, since the portal opens the target for each reader with their own access. An anchor with a download attribute (<a href=\"mcp://...\" download>) is not a link: it offers the declared file for the reader to save, and is accepted. A reference the content loads and the asset does not declare after the call is reported back as undeclared_references and resolves to nothing. A referenced asset resolves to its CURRENT content on every load, which is how a report reads a data file another job refreshes. Only something you can read may be declared, and declaring it lets everyone this asset is shared with load it through this asset, including anyone holding a public link.",
      "items": {"type": "string"},
      "maxItems": 20
    },
    "limit": {
      "type": "integer",
      "description": "Max results for list/list_versions/list_collections (default 50, max 200), search (default 20, max 100), or captures per page for provenance (default 20, max 100)"
    },
    "version": {
      "type": "integer",
      "description": "Version number (required for revert; for publish_version the version readers are served, the newest when omitted; for get_content, locate, outline and stats the version to read, the one you are served when omitted: a version you are not served or the asset no longer keeps is refused, naming the ones you can read; for capture and export the version drawn or exported, the one you are served when omitted)"
    },
    "collection_id": {
      "type": "string",
      "description": "Collection ID (required for get_collection, update_collection, delete_collection, set_sections)"
    },
    "view_id": {
      "type": "string",
      "description": "Saved view ID (required for run_view); list_views lists the views you can open"
    },
    "search": {
      "type": "string",
      "description": "Substring filter for list_collections"
    },
    "query": {
      "type": "string",
      "description": "Free-text relevance query for the 'search' action. Ranks the assets you can open in the scope (default all: yours and those shared with you) by semantic + keyword similarity; total counts every result and offset pages them."
    },
    "offset": {
      "type": "integer",
      "description": "Offset for paginated results (list, search, list_collections), or captures to skip counting back from the newest (provenance)"
    },
    "sections": {
      "type": "array",
      "description": "Sections with asset references (for create_collection and set_sections)",
      "items": {
        "type": "object",
        "required": ["title", "items"],
        "additionalProperties": false,
        "properties": {
          "title": {
            "type": "string",
            "description": "Section title"
          },
          "description": {
            "type": "string",
            "description": "Optional section description"
          },
          "items": {
            "type": "array",
            "description": "Assets in this section",
            "items": {
              "type": "object",
              "required": ["asset_id"],
              "additionalProperties": false,
              "properties": {
                "asset_id": {
                  "type": "string",
                  "description": "ID of the asset to include"
                }
              }
            }
          }
        }
      }
    }
  }
}`)

// ManageFeedback is the JSON Schema for the manage_feedback tool input.
var ManageFeedback = json.RawMessage(`{
  "type": "object",
  "required": ["action"],
  "additionalProperties": false,
  "properties": {
    "action": {
      "type": "string",
      "enum": ["list", "create", "get", "reply", "resolve", "request_validation", "respond_validation", "edit", "delete", "update", "report"],
      "description": "Action to perform. report (to the platform's operator, never a thread: kind=blocked, the default, is what the platform could not do for you, the first time a refusal you cannot fix by correcting your arguments, a missing tool, parameter or action, a limit or gate that forces a workaround, or a wrong or unclear error stops you, and takes trying_to and blocked_by (required), tool, suggestion; kind=improvement is what would have made you faster or more capable, and takes observed, proposal and benefit (required), benefit_kind, tool; both take calls, and no body or target. A fact about the data goes to memory_capture instead. Never put data a tool returned, or a credential, in a report: one holding either is refused). list (with NO target = the feedback waiting on you, as your portal Worklist shows it: open threads needing resolution on the assets and collections you own or can edit, General threads when the General feedback list reaches you, and threads awaiting your validation; with a target = threads on that one asset, collection, prompt, knowledge page or the standalone channel, and with messages=true what was said in each). A comment on an epic or a work item is written and read with manage_project (comments, comment_add), which takes WEB-42. Every thread action is the portal's own route served as you, so you may do exactly what you could do in the portal. create (open a new thread with body, attachments or both as its first comment, on exactly one of asset_id, collection_id, prompt_id, knowledge_page_id, or target_type=standalone; anyone who can view the target may, and you are the author). get (one thread + its timeline). reply (post a comment, with attachments when it has files). resolve (mark resolved). request_validation (route a validation request to the thread author). respond_validation (the thread author records validated/disputed via validation_result). edit (replace the text of a message you wrote, and add the attachments named; thread_id, event_id and body). delete (remove a message you wrote, or any message on a target you own or edit; thread_id and event_id). Only comments and replies can be edited or deleted; an approval, rejection, rating, status change or validation result cannot. The Discussions of a project are its topics, each a thread with a title, which everyone who can open the project reads and writes. With project_id: list (its topics, those that are pinned first, narrowed by query, show and tags), create (start one: title, body, tags, attachments), delete with thread_id and no event_id (the whole topic: yours, or any for a Lead). get answers a topic with its replies, its tags, its work items and what you may do; reply answers it, unless it is closed. update (change a topic by thread_id: title, tags, closed, answer_event_id, or work_ref to link a work item made from it, for whoever started it and the project's Leads; pinned for a Lead; or, with project_id and news, what the person is told of)."
    },
    "project_id": {
      "type": "string",
      "description": "The project whose topics list, create, delete and update are about"
    },
    "title": {
      "type": "string",
      "description": "For create and update of a topic: its title, at most 200 characters. No other thread has one"
    },
    "tags": {
      "type": "array",
      "items": {"type": "string"},
      "description": "For a topic: its tags, at most 10 free words, which replace those it has on update; for a list of topics, those with any of them"
    },
    "query": {
      "type": "string",
      "description": "For a list of topics: words that stand in the title, the tags or a message"
    },
    "show": {
      "type": "string",
      "enum": ["open", "new", "mine", "closed"],
      "description": "For a list of topics: the open ones, those somebody else wrote in since the person opened them, those they started, or the closed ones. Left out, all of them"
    },
    "pinned": {
      "type": "boolean",
      "description": "For update: whether the topic stands first in the list. For a Lead of the project"
    },
    "closed": {
      "type": "boolean",
      "description": "For update: true closes the topic, which then takes no reply, and false opens it again"
    },
    "answer_event_id": {
      "type": "string",
      "description": "For update: the reply that answers the topic, an event id from action=get, or an empty string for none"
    },
    "work_ref": {
      "type": "string",
      "description": "For update: a work item of the same project made from the topic, such as OPS-42, or from its message event_id"
    },
    "news": {
      "type": "string",
      "enum": ["all", "mine"],
      "description": "For update with project_id: all tells the person of every new topic of the project, mine only of the topics they wrote in"
    },
    "asset_id": {
      "type": "string",
      "description": "Scope list to one asset, or the asset create opens a thread on; unused for thread-id actions"
    },
    "collection_id": {
      "type": "string",
      "description": "Scope list to one collection, or the collection create opens a thread on"
    },
    "prompt_id": {
      "type": "string",
      "description": "Scope list to one prompt, or the prompt create opens a thread on"
    },
    "knowledge_page_id": {
      "type": "string",
      "description": "Scope list to one knowledge page, or the knowledge page create opens a thread on"
    },
    "target_type": {
      "type": "string",
      "description": "asset, collection, prompt, knowledge_page or project with that target's id, or 'standalone' to scope list to, or create a thread on, the general channel (feedback not tied to an asset, collection, prompt or knowledge page)"
    },
    "trying_to": {
      "type": "string",
      "description": "For action=report: the task you were trying to do, in a sentence"
    },
    "blocked_by": {
      "type": "string",
      "description": "For action=report: what stopped you: the refusal, the missing parameter or tool"
    },
    "tool": {
      "type": "string",
      "description": "For action=report: the tool involved, if one was"
    },
    "suggestion": {
      "type": "string",
      "description": "For action=report: what would have let you finish"
    },
    "calls": {
      "type": "array",
      "items": {"type": "string"},
      "description": "For action=report: the calls involved, as mcp:call:<id> references (a result's call_id), never their results"
    },
    "observed": {
      "type": "string",
      "description": "For action=report kind=improvement: what was slow, repetitive or awkward, stated as what you did (twelve calls to fetch and edit each asset)"
    },
    "proposal": {
      "type": "string",
      "description": "For action=report kind=improvement: the specific tool, parameter, action, page or behavior that would remove it. 'Better docs' or 'faster queries' is not one"
    },
    "benefit": {
      "type": "string",
      "description": "For action=report kind=improvement: what changes: fewer calls or tokens, one step instead of a workaround, a task that becomes possible"
    },
    "benefit_kind": {
      "type": "string",
      "enum": ["possible", "fewer_steps", "fewer_calls", "fewer_tokens"],
      "description": "For action=report kind=improvement: the benefit as one kind, optional"
    },
    "thread_id": {
      "type": "string",
      "description": "Feedback thread or topic ID (required for get, reply, resolve, request_validation, respond_validation, edit, delete, update; to start a thread, use action=create)"
    },
    "body": {
      "type": "string",
      "description": "Comment text, in Markdown (required for reply and for create, where it is the thread's first comment, unless attachments are given, and for edit, where it replaces the message's text). At most 20,000 characters"
    },
    "attachments": {
      "type": "array",
      "items": {"type": "string"},
      "maxItems": 20,
      "description": "For create, reply and edit on a page, an epic or a work item of a project, or in one of its topics: the files that go with the comment, as ids or references (mcp:resource:<id>) of managed resources you can open. A file of the project's own library is attached where it is; one from another library is copied into the discussion's folder of the project (discussions/ops-42, or discussions for a topic). The people of the project then open it by the library's own rule"
    },
    "event_id": {
      "type": "string",
      "description": "For edit and delete: the message to change, an event id from action=get; for update with work_ref, the message the work item was made from"
    },
    "kind": {
      "type": "string",
      "enum": ["comment", "question", "correction", "rating", "approval", "rejection", "suggestion", "blocked", "improvement"],
      "description": "For create: what the thread is (default comment). For report: blocked (default) or improvement"
    },
    "visibility": {
      "type": "string",
      "enum": ["internal", "shared"],
      "description": "For create: internal (default) is seen by your organization's people; shared by everyone who can open the target, external people included. A thread opened by a person of an external persona is shared whatever this says"
    },
    "anchor": {
      "description": "For create: where in the target the thread points, a JSON object (for example {\"line\": 12}) or a string holding one",
      "anyOf": [{"type": "object"}, {"type": "string"}]
    },
    "target_version": {
      "type": "integer",
      "description": "For create: the version of the target the thread was written against"
    },
    "status": {
      "type": "string",
      "description": "Filter a targeted list by thread status (open, answered, resolved, wont_fix, acknowledged)"
    },
    "validation_state": {
      "type": "string",
      "description": "Filter a targeted list by validation state (none, pending, validated, disputed)"
    },
    "requires_resolution": {
      "type": "boolean",
      "description": "Filter a targeted list to threads that do (true) or do not (false) require resolution; for create, whether the new thread requires resolution"
    },
    "messages": {
      "type": "boolean",
      "description": "For a list with a target: answer each thread with its events, as get does, so one call reads what was said in all of them. A page then holds at most 50 threads and 200 events; a thread with more has its newest, and events_left_out says how many older ones there are"
    },
    "validation_result": {
      "type": "string",
      "enum": ["validated", "disputed"],
      "description": "For respond_validation: the author's outcome on a validation request"
    },
    "validation_reason": {
      "type": "string",
      "description": "For respond_validation: optional reason recorded on the validation_result event (useful when disputed)"
    },
    "limit": {
      "type": "integer",
      "description": "Max results (default 50, max 200)"
    },
    "offset": {
      "type": "integer",
      "description": "Offset for paginated results"
    }
  }
}`)

// ManageTable is the JSON Schema for the manage_table tool input
// (#1428). It is keyed by reference rather than by an id, which is what lets
// one tool serve every kind of stored file: the kind travels inside the
// reference, so there is no per-kind argument and no second tool.
var ManageTable = json.RawMessage(`{
  "type": "object",
  "required": ["action"],
  "additionalProperties": false,
  "properties": {
    "action": {
      "type": "string",
      "enum": ["register", "list", "unregister", "check"],
      "description": "What to do: register the file as a table, list the registrations already over it, unregister one, or check whether a table could be registered on a connection without registering anything. list answers with table_registrations, one row per registration; the same registrations appear as tables on a search hit and a fetched document, projected for querying rather than for maintenance. A file converted to Parquet (a CSV that is large, gzipped, or given typed columns; a Parquet file storing unsigned 32- or 64-bit integers) is converted after register answers: the answer and list carry state converting with read_bytes of total_bytes until the table is made, and state failed with the reason if it is not. check takes connection and, optionally, table_name, and answers with the catalog and schema the table would go in, or the refusal register would give, which names the connections you can register on."
    },
    "reference": {
      "type": "string",
      "description": "The stored file to act on, named by the reference a search hit or fetch document carries: mcp:resource:<id> for uploaded reference material, mcp:asset:<id> for a saved asset. Pass it verbatim. Required for register and list; unregister takes registration_id instead, since a registration already knows its file."
    },
    "connection": {
      "type": "string",
      "description": "Trino connection whose scratch schema the table is created in (required for register and check). Call list_connections to see the connections you can reach; only a connection an administrator has given a scratch catalog and schema can hold a table."
    },
    "table_name": {
      "type": "string",
      "description": "Name for the registered table (register, check). Optional: the default is a slug of the file's name. Either way the name is prefixed with your persona, because the scratch schema is shared by everyone granted the connection."
    },
    "registration_id": {
      "type": "string",
      "description": "Registration to drop (required for unregister). Call action=list and read the registration_id off a row of table_registrations."
    },
    "follow": {
      "type": "boolean",
      "description": "For register: whether the table follows the file. Defaults to true: each revision or version written over the file -- manage_resource replace_content, an asset edit, a script's platform.export -- moves the table onto the new contents, and the write's result says so. Pass false to pin the table to the version of the file it is registered over, for a report that must keep returning the same rows until somebody registers it again; a later write then reports the table as behind the file."
    },
    "header": {"type": "boolean", "description": "For register, a CSV: whether its first line names the columns. Defaults to true. Pass false for a file with no header line: every line is a row, and the columns are named by columns or col1, col2, ... A register whose first line looks like data answers a warning naming header: false."},
    "columns": {"type": "array", "items": {"type": "string"}, "description": "For register, a CSV: its column names in order, one per field, each \"name\" or \"name TYPE\" (BIGINT, DOUBLE, DECIMAL(p,s), DATE, TIMESTAMP, BOOLEAN, VARCHAR). They replace the header's names, or name a file with header: false. Without a type a column is VARCHAR; a typed column has the file converted to a Parquet copy, as a CSV over the size read in place or a .csv.gz always is."},
    "repair": {
      "type": "boolean",
      "description": "For register: save a corrected version of the file and register that, when the file cannot be read as a table the way it is stored. A CSV whose lines end in a carriage return rather than a newline, one with a line break inside a cell, or one whose bytes are a legacy code page rather than UTF-8, is refused without this and the refusal says what is wrong with it. With it, a corrected version is written through the file's own version history -- the uploaded bytes stay as the version before it and the correction is revertible -- and the result says what changed. The choice is kept on the registration: a later version of the file carrying the same defect is corrected the same way and the table is moved onto the corrected version, which is what a source that repeats one defect on a schedule needs. A file in a wide encoding (UTF-16, UTF-32) is refused whether or not this is set: it has to be re-exported as UTF-8 CSV. A JSON-lines file is never corrected, because its values already come back exactly; a line the reader cannot read is refused by its line number whether or not this is set."
    }
  }
}`)

// ManageResource is the JSON Schema for the manage_resource tool input
// (#1487). Content arrives in one of two fields rather than one field with an
// encoding flag, so a caller cannot declare an encoding the bytes are not in.
var ManageResource = withProperties(json.RawMessage(`{
  "type": "object",
  "required": ["action"],
  "additionalProperties": false,
  "properties": {
    "action": {
      "type": "string",
      "enum": ["create", "replace_content", "update", "copy", "move", "get", "list", "delete", "extract", "upload_link", "download_link", "outline", "locate", "get_content", "stats", "diff", "patch"],
      "description": "What to do: get a link to PUT files to, from your shell for a file too large for a tool call or from an external service that delivers its output by URL (upload_link: name the folder, unless it is the top level, content_type and size_bytes, and a filename for one file, or max_files and no filename to have the service name each file in the URL, upload_url/<filename>; each file is filed there as you, and the answer to each PUT names its reference for extract or manage_site publish; a PUT that files nothing can be sent again), get a short-lived link anybody can download a file from with no sign-in, to hand a file to a connection or service that takes one by URL (download_link: name the file by reference or address, or several with references or filenames, up to 1,000, or a folder at any count, for one link to a zip of them, up to the zip size in Admin > Settings > Resources; expires is single_download, the default, which ends after the first full download or an hour, or 6h), file new content as a managed resource (create), write new content over an existing one (replace_content; to change part of a text file, use patch), put a stored file somewhere else (copy: reference names the file, and path, scope and filename where the copy goes; move: reference, and path, scope or both, keeping its id, history and references; both take several files with references, or filenames in folder, up to 500. A move with folder and no filenames or references moves the folder itself, with every file and folder in it, to the library scope and scope_id name and the path given, in one step or not at all: call it with dry_run=true first), change an existing one's display_name, description, tags, index or attributes without touching its content (update; given a path and no reference, update sets the folder's description and attributes instead; the description is what search matches a folder of files that are not indexed one by one on), read what is filed at a path or a reference without its bytes (get), report the files under a folder (list), move a file to Trash, or several named by references or filenames in one call, where a person can restore them in the portal for 30 days unless the platform keeps them longer or shorter (delete), write the files inside a stored zip, gzip or gzipped tar archive, or the objects under a bucket prefix (from_bucket), out as managed resources of their own (extract), or read and edit the text of one file by its reference (outline, locate, get_content, stats, diff, patch: anchored edits recorded as its next version). A get finding nothing is an answer and not a failure: an empty address and a reference naming a file that is gone or outside what you can see both report found=false, the same way fetch reports a dangling reference, so a create-or-replace decides on it. A replacement moves every table registered over the file that follows it (the default) onto the new contents, and reports each table in its result; a table registered with follow=false stays on the version it was registered over and is reported as behind."
    },
    "reference": {
      "type": "string",
      "description": "The managed resource to act on, named by its mcp:resource:<id> reference or its mcp:// address, either as a search hit, a fetch document or a create reported it; an address the file was moved away from still finds it. Required for replace_content, update, copy, move, outline, locate, get_content, stats, diff and patch (a move of a folder takes folder instead), and for extract, where it names the archive (or pass from_bucket instead). For get, delete and download_link it is the alternative to scope + path + filename; pass one or the other, and pass it verbatim."
    },
    "size_bytes": {
      "type": "integer",
      "minimum": 1,
      "description": "For upload_link: the most each file may be, in bytes, at most the deployment's upload limit. A larger PUT is refused and can be sent again smaller."
    },
    "max_files": {
      "type": "integer",
      "minimum": 1,
      "maximum": 100,
      "description": "For upload_link: how many files the link takes, default 1. With more than one, pass no filename: each file is PUT to upload_url/<filename>."
    },
    "ttl_seconds": {
      "type": "integer",
      "minimum": 1,
      "maximum": 86400,
      "description": "For upload_link: how long the link lives, default 900 (15 minutes), at most 86400 (a day, for a service whose job waits in a queue)."
    },
    "expires": {
      "type": "string",
      "enum": ["single_download", "6h"],
      "description": "For download_link: single_download (the default) ends after the first full download, or after an hour if it is never downloaded; a HEAD request or a byte-range read does not count as the download. 6h works for anyone holding it for six hours."
    },
    "if_exists": {
      "type": "string",
      "enum": ["fail", "replace"],
      "description": "What a create, a copy, an extract or a PUT to an upload_link does when a file is already at that address: fail, the default, refuses it, and replace records the NEXT VERSION of the file that is there, keeping its id, its uri and its filename. For upload_link the choice is made when the link is issued: a link issued without replace never overwrites a file. Pass replace to make a create idempotent, which is what a script landing one rolling file per source wants: it needs no memory of the id it wrote last time, and the result says which of the two happened. An extract checks every member's address before it writes any, so without replace an archive with one member whose address is taken writes nothing."
    },
    "summary": {
      "type": "boolean",
      "description": "For extract: answer counts written, created, revised, renamed and skipped, the bytes, the folder and the first 10 members, in place of every member. Unset, an extract of more than 50 members summarizes; pass false for every member."
    },
    "job": {
      "type": "string",
      "description": "For extract, alone with action: read an extract running in the background. An extract of more than 500 members or 1 GiB answers at once with a job; this reads its progress and, once done, its summary."
    },
    "members": {
      "type": "string",
      "description": "Which files of the archive to extract (extract), as a glob: *.csv takes every CSV wherever it is filed in the archive, and a pattern with a slash, such as exports/*.csv, is matched against the member's whole path. Omit it to extract every file. A pattern matching nothing is refused and the refusal lists what the archive holds."
    },
    "from_bucket": {
      "type": "object",
      "required": ["connection", "bucket"],
      "additionalProperties": false,
      "description": "For extract, in place of reference, for a bucket that lives outside the platform, such as a partner's delivery bucket: write the objects under a prefix of a bucket on an S3 connection out as managed resources of path, each at its path under the prefix, so a media folder of tens of thousands of files arrives from where it already sits without a tool call carrying its bytes. Your persona must hold s3_list and s3_object and may use the connection, and the bucket must be inside its bucket_prefix: nothing beyond what those two tools reach; the extract limits of Admin > Settings > Resources (files, bytes per file, total bytes) are checked from the listing before anything is written, and if_exists works as for an archive. The objects are read and written one at a time inside this call.",
      "properties": {
        "connection": {"type": "string", "description": "The S3 connection, by name; always named."},
        "bucket": {"type": "string", "description": "The bucket."},
        "prefix": {"type": "string", "description": "The folder in the bucket, for example exports/media/; empty for the whole bucket."}
      }
    },
    "force": {
      "type": "boolean",
      "description": "Delete a file even though something still points at it (delete). Without it a delete is refused while an asset references the file, a prompt attaches it, or a query-engine table is registered over it, and the refusal says how many of each. With it the file goes to Trash, each of those points at a file that is not there until it is restored, and any table over it is dropped. With references or filenames it applies to every file, and each forced one lists what it broke."
    },
    "permanent": {
      "type": "boolean",
      "description": "For delete: true deletes for good at once, the content and every version removed from storage, instead of into Trash. It cannot be undone. A managed script's delete does this when it leaves permanent out; false moves its file to Trash. It also takes a file that is already in Trash, by its reference. A file something points at still needs force. For data that has to be erased, such as personal data."
    },
    "references": {
      "type": "array",
      "items": {"type": "string"},
      "description": "For delete, copy, move and download_link, in place of reference: several files in one call, each by its mcp:resource:<id> reference or its mcp:// address, up to 500 (1,000 for download_link). Each is checked and acted on as its own call would be; the answer lists applied and skipped (left_out for download_link), and a file that is not there, one you cannot see, or one something still points at (delete without force) or that the target already holds (copy without if_exists=replace) is skipped with why instead of failing the call. A script acts on a list this way in one platform.call."
    },
    "filenames": {
      "type": "array",
      "items": {"type": "string"},
      "description": "In place of filename: several files in one folder, answered as references is. For delete they are in the folder scope, scope_id and path name; for copy, move and download_link in folder."
    },
    "dry_run": {
      "type": "boolean",
      "description": "For a patch: resolve every edit and return the same report and diff, writing nothing. For a move of a folder: move nothing, and answer what the move would do. The answer gives the number of files and their size, the names already taken where it goes (one refuses the whole move), the sites that serve files of the folder and would stop, and who can open the files now and after."
    },
    "confirm": {
      "type": "string",
      "description": "For a move of a folder a site serves: the confirm value of the dry run or of the refusal, which names those sites. A site keeps the library and path it was given, so its pages stop serving the files; tell the person before you confirm. A site that starts serving the folder later needs a new value."
    },
    "folder": {
      "type": "string",
      "description": "For copy, move and download_link: the folder filenames are in, as a path in the library scope and scope_id name or as its mcp:// address ending in /; \"/\" is the top level of that library. For move without filenames or references it is the folder to move: a path in your own library, or the folder's mcp:// address in any library, such as mcp://persona/marketing/drafts/. For download_link without filenames it is the folder to zip, with everything beneath it at every depth: each file keeps its path below it. The link holds the files as they are when it is made; a file added later is never in it."
    },
    "limit": {
      "type": "integer",
      "description": "How many matches a locate reports (default 20), or how many files one page of a listing holds (list). Defaults to 100, which is also the largest page; narrow by path rather than asking for more."
    },
    "offset": {
      "type": "integer",
      "description": "How many files to skip before the page (list). The result says when there are more and which offset asks for them."
    },
    "content": {
      "type": "string",
      "description": "The file as text: CSV, JSON, Markdown, SVG. Pass this or content_base64, not both."
    },
    "content_base64": {
      "type": "string",
      "description": "The file as base64-encoded bytes, for a binary file such as a PNG or a PDF. Pass this or content, not both."
    },
    "content_type": {
      "type": "string",
      "description": "Media type the bytes are, for example image/svg+xml, text/markdown, text/html, text/csv or image/png. REQUIRED for create, and not detected for you: SVG, HTML, JSX and Markdown all read as plain text to a byte sniffer, and a file stored as text/plain is served under nosniff, which stops a browser rendering it as an image or a document. replace_content keeps the type the resource already carries when you omit it, so send one there only to change what family the file is; a file stored under a generic type (text/plain or application/octet-stream) is re-detected from its bytes instead, which is the way back for one written before the declaration was required. On update it changes the file's type in place with no new content and no new version: it is checked against the stored bytes and the file's name, so image/svg+xml is taken for an SVG filed as text/plain and refused for a PNG. Fetch mcp:knowledge_page:platform-content-types-for-stored-files for the types this platform stores."
    },
    "content_types": {
      "type": "array",
      "items": {"type": "string"},
      "maxItems": 20,
      "description": "For upload_link, in place of content_type: the types the link takes, for example [\"image/png\", \"image/jpeg\", \"image/svg+xml\"], so one link files mixed types. Each PUT states its own type in its Content-Type header, and a PUT whose type is not on the list is refused with 415 naming the list and files nothing. Each file's type must still match its name and bytes. List an active type such as image/svg+xml or text/html only if the link should file one."
    },
    "content_types_by_extension": {
      "type": "object",
      "additionalProperties": {"type": "string"},
      "description": "For extract: the type to file members under by their extension, for example {\".svg\": \"image/svg+xml\"}. Without it a member's type is detected from its name and bytes, which never names an active type (SVG, HTML, JavaScript), so an SVG in a zip is filed as text/plain. Each type must agree with its extension."
    },
    "filename": {
      "type": "string",
      "description": "Name of the file, for example weather-daily.csv. For copy it is the copy's name, the source's when left out; a move takes none. Required for create, and for a get, a delete or a download_link that names the address rather than a reference. For upload_link it names the one file the link takes; leave it out to have the uploader name each file in the URL. It is normalized to lowercase with spaces made hyphens and other punctuation dropped, and it becomes part of the resource's permanent mcp:// uri. replace_content ignores it: a replacement never renames the file, because the name is embedded in every reference to it. For extract it is optional and names the one selected member's file directly in path, which gives a monthly delivery whose member is called export_2026_10.csv one stable address (delivery.csv, say) to register a table over; without it each member keeps its own name."
    },
    "display_name": {
      "type": "string",
      "description": "Human-readable name shown in the resource library (required for create; update changes it)."
    },
    "path": {
      "type": "string",
      "description": "The folder path the file is filed under inside its library, for example datasets or datasets/media-manager/shows. Leave it out for a file at the top level of its library, whose uri is then mcp://project/<id>/report.pdf; \"/\" says the same. A move without it keeps the file's folder, and a move with \"/\" puts the file at the top level. Required for extract, where the members are filed under it, or at the top level with \"/\", and each member's own folders are created beneath it (a folder name the library cannot hold is converted the way a folder upload converts it: Q3 Reports becomes q3-reports). A folder itself always has a name. For list it is the folder the listing is rooted at, and everything beneath it at every depth is included (omit it for the whole library). For a move of a folder it is the path the folder has afterwards, its own name included, such as brand/guide; omit it to keep the path it has. Slash-separated; each folder name is lowercase letters, digits and hyphens starting with a letter or digit, at most 31 characters; at most 8 folders deep and 200 characters overall; no leading or trailing slash. It becomes part of the resource's mcp:// uri. Two files with the same filename in the same folder collide; in two folders they do not."
    },
    "description": {
      "type": "string",
      "description": "What the file is and what reads it (required for create; for extract it labels every member created, and defaults to naming the archive and the member). It is what a person browsing the library and a search hit both show, so a file with no description is one nobody can place."
    },
    "tags": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Tags for filtering in the library (create, update, where they replace the file's tags). Lowercase letters, digits and hyphens."
    },
    "index": {
      "type": "string",
      "enum": ["full", "metadata", "none"],
      "description": "How search indexes the file (create, replace_content, update, copy, extract). full: its name, description, folder, filename, tags and a prefix of its contents. metadata: the name, description, folder, filename and tags, no contents read. none: not in search one by one; the file is still listed, fetched, versioned and referenced like any other, and the folder it is in is found by search as one entry. Pass none when writing many files of data nobody searches by value, such as a backfill of daily exports, and metadata for many files people search by name, such as poster art. Omit it and the deployment's rules decide; a rule can also cap what you ask for, and the result reports the policy the file got. replace_content and update keep the file's policy unless you pass one; a copy keeps its source's, or with if_exists=replace that of the file it replaces."
    },
    "scope": {
      "type": "string",
      "enum": `+libscope.JSON+`,
      "description": "Which library the file is in. For create, get and delete this defaults to user, your own scope, which every signed-in caller may write; project is a project's Resources folder, which its team reads and its Leads and Members write; persona is that persona's folder, and global takes an administrator or a write grant on the folder. A refusal names the scope rather than the file. For copy and move it is the library the file or folder goes to: a copy with none goes to yours, and a move with none stays in the file's own. For list, omitting it means every library you can see rather than only your own."
    },
    "scope_id": {
      "type": "string",
      "description": "The persona name for scope=persona, the project's id for scope=project (manage_project get returns it as resources_folder), or the user for scope=user. Defaults to you for scope=user; must be empty for scope=global."
    },
    "change_summary": {
      "type": "string",
      "description": "Why the content changed (replace_content, patch, and an extract that records a member as the next version of a file). It is what the file's version history shows beside this revision, so a person reading the history sees the reason without having to find the run that made it."
    },
    "visible_from": {
      "type": "string",
      "description": "When sites start showing the file (create, update): an ISO 8601 time with its zone, for example 2027-03-01T08:00:00-08:00. Before it, no site that makes pages from the file's folder, or serves the folder, has a page, a title, a list entry or an address for it; anyone who can open the folder still sees the file here. The site changes within a minute of the time, with nothing scheduled. Pass an empty string to clear it; left out, an update keeps the time the file has, as new content does."
    },
    "visible_until": {
      "type": "string",
      "description": "When sites stop showing the file (create, update), read as visible_from is; it must be after visible_from. An empty string clears it."
    }
  }
}`), withFileFilter, withFileText)
