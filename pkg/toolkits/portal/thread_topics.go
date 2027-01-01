package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// manage_feedback on the Discussions of a project (#3597): a topic is a thread
// about a project, with a title. A project as the target lists, starts and
// deletes topics, update changes one, and what is said in one is read, written,
// edited and deleted by its thread_id, as in every other thread. Each is the
// portal's own route served as the caller, so an agent reads and changes what the
// person it acts for could, and a project they cannot open is not there.

const (
	threadTargetProject = "project"
	projectsRoute       = "/api/v1/portal/projects/"
	fieldProjectID      = "project_id"
	// topicsPerPage is how many topics a list answers without a limit, and
	// topicsMost the most it can.
	topicsPerPage = 50
	topicsMost    = 200
)

// topicsPath is a route under the topics of a project.
func topicsPath(projectID, rest string) string {
	return projectsRoute + url.PathEscape(projectID) + "/topics" + rest
}

func topicPath(projectID, threadID string) string {
	return topicsPath(projectID, "/"+url.PathEscape(threadID))
}

// field is one input field, and whether the call has it.
type field struct {
	name string
	set  bool
}

// firstSet is the name of the first field the call has, "" for none.
func firstSet(fields []field) string {
	for _, f := range fields {
		if f.set {
			return f.name
		}
	}
	return ""
}

// ofProject reports a call about the topics of a project.
func (in manageFeedbackInput) ofProject() bool {
	return in.ProjectID != "" || in.TargetType == threadTargetProject
}

// topicField is the first field a call has that only a topic of a project takes,
// beside the project.
func topicField(in manageFeedbackInput) string {
	return firstSet([]field{
		{"title", in.Title != nil},
		{"tags", in.Tags != nil},
		{"query", in.Query != ""},
		{"show", in.Show != ""},
		{"pinned", in.Pinned != nil},
		{"closed", in.Closed != nil},
		{"answer_event_id", in.AnswerEventID != nil},
		{"work_ref", in.WorkRef != ""},
		{"news", in.News != ""},
	})
}

// threadOnlyField is the first field a call has that a topic does not take.
func threadOnlyField(in manageFeedbackInput) string {
	return firstSet([]field{
		{"asset_id", in.AssetID != ""},
		{fieldCollectionID, in.CollectionID != ""},
		{"prompt_id", in.PromptID != ""},
		{"knowledge_page_id", in.KnowledgePageID != ""},
		{"target_type " + in.TargetType, in.TargetType != "" && in.TargetType != threadTargetProject},
		{"kind", in.Kind != ""},
		{"visibility", in.Visibility != ""},
		{"anchor", in.Anchor != nil},
		{"target_version", in.TargetVersion != 0},
		{"requires_resolution", in.RequiresResolution != nil},
		{fieldStatus, in.Status != ""},
		{fieldValidationState, in.ValidationState != ""},
		{"messages", in.Messages},
	})
}

// topicsRefusal is what is wrong with a call about the topics of a project, ""
// for nothing.
func topicsRefusal(in manageFeedbackInput) string {
	if f := threadOnlyField(in); f != "" {
		return "the topics of a project take no " + f + ": list them with query, show and tags, start one with title, tags, body and attachments, and read one with action=get"
	}
	if in.ProjectID == "" {
		return "project_id is required for the topics of a project"
	}
	return ""
}

// handleListTopics answers a page of the topics of a project.
func (t *Toolkit) handleListTopics(ctx context.Context, caller mcpcontext.Caller, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	if refusal := topicsRefusal(input); refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	limit := input.Limit
	if limit <= 0 {
		limit = topicsPerPage
	}
	limit = min(limit, topicsMost)
	if input.Offset%limit != 0 {
		return toolkit.ErrorResult("offset must be a multiple of limit, which is " + strconv.Itoa(limit)), nil, nil
	}
	q := url.Values{"page": {strconv.Itoa(input.Offset/limit + 1)}, "per_page": {strconv.Itoa(limit)}}
	if input.Query != "" {
		q.Set("q", input.Query)
	}
	if input.Show != "" {
		q.Set("f.show", input.Show)
	}
	if input.Tags != nil {
		q["f.tag"] = *input.Tags
	}
	var page struct {
		Items []json.RawMessage `json:"items"`
		Total int               `json:"total"`
	}
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, topicsPath(input.ProjectID, "/list?"+q.Encode()), nil, "list the topics"}, &page); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{"topics": portalPage{Data: page.Items}.rows(), fieldTotal: page.Total})
}

// handleStartTopic starts a topic with its first message.
func (t *Toolkit) handleStartTopic(ctx context.Context, caller mcpcontext.Caller, input manageFeedbackInput, message messagePayload) (*mcp.CallToolResult, any, error) {
	if refusal := topicsRefusal(input); refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	if input.Title == nil {
		return toolkit.ErrorResult("title is required to start a topic of a project"), nil, nil
	}
	raw, err := wirejson.Marshal(struct {
		Title *string   `json:"title"`
		Tags  *[]string `json:"tags,omitempty"`
		messagePayload
	}{input.Title, input.Tags, message})
	if err != nil {
		return toolkit.ErrorResult("encoding the topic: " + err.Error()), nil, nil
	}
	var topic map[string]any
	if res := t.readPortal(ctx, caller, portalCall{http.MethodPost, topicsPath(input.ProjectID, ""), raw, "start the topic"}, &topic); res != nil {
		return res, nil, nil
	}
	t.addTopicURL(topic, input.ProjectID)
	return toolkit.JSONResultTyped(topic)
}

// addTopicURL says where a topic opens in the portal, where its address is known.
func (t *Toolkit) addTopicURL(topic map[string]any, projectID string) {
	if id, _ := topic["id"].(string); id != "" && t.baseURL != "" {
		topic["portal_url"] = t.baseURL + "/portal/projects/" + url.PathEscape(projectID) + "/discussions/" + url.PathEscape(id)
	}
}

// readTopic answers a topic with everything said in it, as action=get answers
// every other thread: what it is beside its events.
func (t *Toolkit) readTopic(ctx context.Context, caller mcpcontext.Caller, projectID, threadID string) (topic map[string]any, events any, refusal *mcp.CallToolResult) {
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, topicPath(projectID, threadID), nil, "read the topic"}, &topic); res != nil {
		return nil, nil, res
	}
	events = topic["events"]
	delete(topic, "events")
	t.addTopicURL(topic, projectID)
	return topic, events, nil
}

// projectOf is the project whose topic a thread is, "" for any other thread.
func (t *Toolkit) projectOf(ctx context.Context, caller mcpcontext.Caller, threadID string) (string, *mcp.CallToolResult) {
	var thread portal.Thread
	if res := t.readPortal(ctx, caller, portalCall{http.MethodGet, threadPath(threadID, ""), nil, readingThread}, &thread); res != nil {
		return "", res
	}
	return thread.ProjectID, nil
}

// topicChange is what PATCH .../topics/{topic} takes: what is left out stays.
type topicChange struct {
	Title  *string   `json:"title,omitempty"`
	Tags   *[]string `json:"tags,omitempty"`
	Pinned *bool     `json:"pinned,omitempty"`
	Closed *bool     `json:"closed,omitempty"`
	Answer *string   `json:"answer,omitempty"`
}

// handleUpdateTopic changes a topic, links a work item to it, or sets what the
// caller is told of in a project.
func (t *Toolkit) handleUpdateTopic(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "changing a topic")
	if refusal != nil {
		return refusal, nil, nil
	}
	if f := threadOnlyField(input); f != "" {
		return toolkit.ErrorResult("action=update changes a topic of a project and takes no " + f + "; the text of a message is changed with action=edit"), nil, nil
	}
	if input.News != "" {
		return t.setTopicNews(ctx, caller, input)
	}
	change := topicChange{input.Title, input.Tags, input.Pinned, input.Closed, input.AnswerEventID}
	if input.ThreadID == "" || change == (topicChange{}) && input.WorkRef == "" {
		return toolkit.ErrorResult("action=update takes thread_id and what to change: title, tags, pinned, closed, answer_event_id or work_ref; or project_id and news"), nil, nil
	}
	if res := t.inItsProject(ctx, caller, &input); res != nil {
		return res, nil, nil
	}
	out := map[string]any{keyThreadID: input.ThreadID, fieldProjectID: input.ProjectID}
	if res := t.changeTopic(ctx, caller, input, change, out); res != nil {
		return res, nil, nil
	}
	if res := t.linkTopicWork(ctx, caller, input, out); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(out)
}

// inItsProject adds the project of the topic that input names by thread_id alone,
// and refuses a thread that is no topic.
func (t *Toolkit) inItsProject(ctx context.Context, caller mcpcontext.Caller, input *manageFeedbackInput) (refusal *mcp.CallToolResult) {
	if input.ProjectID != "" {
		return nil
	}
	if input.ProjectID, refusal = t.projectOf(ctx, caller, input.ThreadID); refusal == nil && input.ProjectID == "" {
		refusal = toolkit.ErrorResult("this thread is no topic of a project; action=resolve settles it")
	}
	return refusal
}

// changeTopic makes one change, unless it changes nothing, and adds what takes it
// back to out.
func (t *Toolkit) changeTopic(ctx context.Context, caller mcpcontext.Caller, input manageFeedbackInput, change topicChange, out map[string]any) *mcp.CallToolResult {
	if change == (topicChange{}) {
		return nil
	}
	raw, err := wirejson.Marshal(change)
	if err != nil {
		return toolkit.ErrorResult("encoding the change: " + err.Error())
	}
	return t.topicUndo(ctx, caller, portalCall{http.MethodPatch, topicPath(input.ProjectID, input.ThreadID), raw, "change the topic"}, out)
}

// topicUndo makes a change that is answered with what takes it back, and adds
// that to out.
func (t *Toolkit) topicUndo(ctx context.Context, caller mcpcontext.Caller, call portalCall, out map[string]any) *mcp.CallToolResult {
	var changed struct {
		Undo json.RawMessage `json:"undo"`
	}
	if res := t.readPortal(ctx, caller, call, &changed); res != nil {
		return res
	}
	if len(changed.Undo) > 0 {
		out["undo"] = changed.Undo
	}
	return nil
}

// linkTopicWork keeps that the work item input names, if any, was made from a
// message of a topic, the first one unless event_id names another, and says so in
// out.
func (t *Toolkit) linkTopicWork(ctx context.Context, caller mcpcontext.Caller, input manageFeedbackInput, out map[string]any) *mcp.CallToolResult {
	if input.WorkRef == "" {
		return nil
	}
	out["work_ref"] = input.WorkRef
	raw, err := wirejson.Marshal(map[string]string{"event": input.EventID})
	if err != nil {
		return toolkit.ErrorResult("encoding the link: " + err.Error())
	}
	return t.readPortal(ctx, caller, portalCall{http.MethodPut, topicPath(input.ProjectID, input.ThreadID) + "/work/" + url.PathEscape(input.WorkRef), raw, "link the work item"}, nil)
}

// setTopicNews sets what the caller is told of in a project's Discussions.
func (t *Toolkit) setTopicNews(ctx context.Context, caller mcpcontext.Caller, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	if input.ProjectID == "" || input.ThreadID != "" {
		return toolkit.ErrorResult("news is set for a project: project_id, and no thread_id"), nil, nil
	}
	raw, err := wirejson.Marshal(map[string]string{"news": input.News})
	if err != nil {
		return toolkit.ErrorResult("encoding the choice: " + err.Error()), nil, nil
	}
	var out map[string]any
	if res := t.readPortal(ctx, caller, portalCall{http.MethodPut, topicsPath(input.ProjectID, "/following"), raw, "set what you are told of"}, &out); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(out)
}

// handleDeleteTopic deletes a topic with its replies.
func (t *Toolkit) handleDeleteTopic(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	caller, refusal := t.threadCaller(ctx, "deleting a topic")
	if refusal != nil {
		return refusal, nil, nil
	}
	out := map[string]any{keyThreadID: input.ThreadID, fieldProjectID: input.ProjectID, "deleted": true}
	if res := t.topicUndo(ctx, caller, portalCall{http.MethodDelete, topicPath(input.ProjectID, input.ThreadID), nil, "delete the topic"}, out); res != nil {
		return res, nil, nil
	}
	return toolkit.JSONResultTyped(out)
}
