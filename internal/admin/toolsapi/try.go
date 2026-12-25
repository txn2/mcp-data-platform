package toolsapi

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/resultbudget"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/personarun"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const maxTryBody = 4 << 20

// TryRequest is what a tool is tried with.
type TryRequest struct {
	Arguments map[string]any `json:"arguments"`
	// Persona runs the tool with the rights of one persona. Empty is the
	// administrator's own access.
	Persona string `json:"persona,omitempty" example:"analyst"`
}

// How a run ended.
const (
	outcomeWorked  = "worked"
	outcomeFailed  = "failed"
	outcomeRefused = "refused"
	outcomeHeld    = "held"
)

const (
	reasonPersona  = "persona"
	reasonApproval = "approval"
	reasonUnknown  = "unknown"
)

// TryAnswer is what came back.
type TryAnswer struct {
	// Outcome is worked, failed, refused for what the caller may not use, or
	// held for an approval.
	Outcome string `json:"outcome" example:"worked" enums:"worked,failed,refused,held"`
	// Reason is why it failed, one of those the Dashboard counts by.
	Reason string `json:"reason,omitempty" example:"system"`
	// Message is why it did not work, as a sentence or as the tool says it.
	Message string `json:"message,omitempty"`
	Hint    string `json:"hint,omitempty"`
	Took    int64  `json:"took_ms" example:"1840"`
	Persona string `json:"persona,omitempty" example:"analyst"`
	// Rights says with whose rights the call was made, and whether something
	// it may have started works with those of somebody else.
	Rights string `json:"rights" example:"The call had the rights of the persona “Analyst”. What belongs to you, your sign-in at a connection among it, was still yours."`
	// Content is what the tool itself answered, Structured the same as values.
	Content    []Block `json:"content"`
	Structured any     `json:"structured,omitempty"`
	// Added is what the platform put with the answer.
	Added []Added `json:"added"`
	// Rows is how many rows a query returned, and Cut is set when there are
	// more. Limit is the limit it stopped at.
	Rows  *int `json:"rows,omitempty" example:"1000"`
	Cut   bool `json:"cut"`
	Limit int  `json:"limit,omitempty" example:"1000"`
	// Approval is the request a held call filed, empty when none was filed.
	Approval string `json:"approval_id,omitempty"`
}

// Block is one part of an answer: a text, a picture, a sound, a file or a
// link to one.
type Block struct {
	Type string `json:"type" example:"text" enums:"text,image,audio,file,link"`
	Text string `json:"text,omitempty"`
	Data []byte `json:"data,omitempty" swaggertype:"string" format:"base64"`
	MIME string `json:"mime,omitempty" example:"image/png"`
	Name string `json:"name,omitempty" example:"receipt.pdf"`
	URI  string `json:"uri,omitempty"`
	Size int64  `json:"size,omitempty" example:"2400000"`
}

// Added is one thing the platform put with an answer.
type Added struct {
	Key   string `json:"key" example:"semantic_context"`
	Title string `json:"title" example:"About the table"`
	Value any    `json:"value"`
}

// try handles POST /api/v1/admin/tools/{name}/try.
//
// @Summary      Try a tool
// @Description  Runs the tool for real, as an assistant's call would run, and answers what came back: the tool's own answer with pictures and files, what the platform added, whether there are more rows, and why it did not work. With persona the run has the rights of that persona and none of the administrator's: the call is recorded with the administrator as the caller and the persona named. Things that belong to a person are still the administrator's own. A call that starts or changes something that works with the rights of somebody else, such as an automation, an application or a site, is refused with persona; run_as of the tool's page names them. An automation that watches the connection, or waits for a file the call saves, runs with the rights of its owner either way, and rights says so. A call a rule holds files a request for approval.
// @Tags         Tools
// @Accept       json
// @Produce      json
// @Param        name  path  string      true  "Name of the tool"
// @Param        body  body  TryRequest  true  "The values"
// @Success      200  {object}  TryAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tools/{name}/try [post]
func (c *Config) try(w http.ResponseWriter, r *http.Request) {
	var in TryRequest
	if err := httpjson.DecodeBody(w, r, &in, maxTryBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Arguments == nil {
		in.Arguments = map[string]any{}
	}
	t := trial{tool: r.PathValue("name"), args: in.Arguments}
	ctx, status, why := c.who(r, &t, in.Persona)
	if why != "" {
		httpjson.WriteError(w, status, why)
		return
	}
	ctx, t.own = resultbudget.Recorded(ctx)
	session, done, err := toolrun.Open(ctx, c.Server)
	if err != nil {
		listanswer.Failed(w, r, "the tool", err)
		return
	}
	defer done()
	httpjson.WriteJSON(w, http.StatusOK, t.run(r.Context(), session))
}

// who is the context the run has, or why there is no run.
func (c *Config) who(r *http.Request, t *trial, name string) (ctx context.Context, status int, why string) {
	if name == "" {
		return c.Callers.Own(r), 0, ""
	}
	all := c.Personas()
	i := slices.IndexFunc(all, func(p *persona.Persona) bool { return p.Name == name })
	if i < 0 {
		return nil, http.StatusBadRequest, "There is no persona with this name."
	}
	t.as = all[i]
	if why := personarun.Refused(t.tool, t.args); why != "" {
		return nil, http.StatusBadRequest, why
	}
	ctx, err := c.Callers.As(r, t.as)
	if err != nil {
		return nil, http.StatusBadRequest, "It is not known who runs the tool. Sign in again."
	}
	return ctx, 0, ""
}

// trial is one run.
type trial struct {
	tool string
	args map[string]any
	as   *persona.Persona
	own  resultbudget.Own
}

func (t *trial) run(ctx context.Context, session *mcp.ClientSession) TryAnswer {
	start := time.Now()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: t.tool, Arguments: t.args})
	out := TryAnswer{Outcome: outcomeWorked, Took: time.Since(start).Milliseconds(), Content: []Block{}, Added: []Added{}, Rights: t.rights()}
	if t.as != nil {
		out.Persona = t.as.Name
	}
	if err != nil {
		out.Outcome, out.Reason, out.Message = outcomeFailed, reasonUnknown, err.Error()
		return out
	}
	t.split(res, &out)
	if res.IsError {
		t.refused(res, &out)
	}
	if out.Outcome == outcomeHeld && out.Approval == "" {
		out.Approval = toolrun.AskApproval(ctx, session, t.tool, t.args, "Tried out by an administrator.")
	}
	return out
}

// rights says with whose rights the call is made.
func (t *trial) rights() string {
	said := "The call had your own access."
	if t.as != nil {
		said = "The call had the rights of the persona “" + cmp.Or(t.as.DisplayName, t.as.Name) + "”. What belongs to you, your sign-in at a connection among it, was still yours."
	}
	if personarun.StartsOthers(t.tool, t.args) {
		said += " An automation it may have started runs with the rights of its owner."
	}
	return said
}

// split tells the tool's own answer from what the platform added.
func (t *trial) split(res *mcp.CallToolResult, out *TryAnswer) {
	n, answered := t.own.Blocks()
	if !answered || n > len(res.Content) || res.IsError {
		n = len(res.Content)
	}
	for _, c := range res.Content[:n] {
		out.Content = append(out.Content, block(c))
	}
	for _, c := range res.Content[n:] {
		out.Added = append(out.Added, addedIn(c)...)
	}
	out.Structured = res.StructuredContent
	if answered && !res.IsError {
		out.Structured = t.own.Structured()
	}
	var rows struct {
		RowCount *int `json:"row_count"`
		Stats    struct {
			Truncated bool `json:"truncated"`
			Limit     int  `json:"limit_applied"`
		} `json:"stats"`
		Truncated bool `json:"truncated"`
	}
	if read(out.Structured, &rows) {
		out.Rows, out.Cut, out.Limit = rows.RowCount, rows.Truncated || rows.Stats.Truncated, rows.Stats.Limit
	}
}

// read decodes a structured answer, whichever form it has, and reports
// whether it fits.
func read(v, into any) bool {
	if v == nil {
		return false
	}
	raw, err := json.Marshal(v)
	return err == nil && json.Unmarshal(raw, into) == nil
}

func block(c mcp.Content) Block {
	switch c := c.(type) {
	case *mcp.TextContent:
		return Block{Type: "text", Text: c.Text}
	case *mcp.ImageContent:
		return Block{Type: "image", Data: c.Data, MIME: c.MIMEType, Size: int64(len(c.Data))}
	case *mcp.AudioContent:
		return Block{Type: "audio", Data: c.Data, MIME: c.MIMEType, Size: int64(len(c.Data))}
	case *mcp.ResourceLink:
		b := Block{Type: "link", Name: cmp.Or(c.Title, c.Name), MIME: c.MIMEType, URI: c.URI}
		if c.Size != nil {
			b.Size = *c.Size
		}
		return b
	case *mcp.EmbeddedResource:
		return file(c.Resource)
	default:
		return Block{Type: "text"}
	}
}

// blockFile is the type of a block that is a file.
const blockFile = "file"

func file(r *mcp.ResourceContents) Block {
	if r == nil {
		return Block{Type: blockFile}
	}
	name := strings.TrimRight(r.URI, "/")
	return Block{
		Type: blockFile, Text: r.Text, Data: r.Blob, MIME: r.MIMEType, URI: r.URI,
		Name: name[strings.LastIndex(name, "/")+1:], Size: int64(len(r.Text) + len(r.Blob)),
	}
}

var addedTitles = map[string]string{
	"semantic_context": "About the table", "column_context": "What the columns mean", "additional_tables": "About the other tables",
	"semantic_fallback": "Tables with a similar name", "memory_context": "What people noted",
	"knowledge_pages": "Knowledge pages about it", "proven_queries": "Queries that worked before",
}

// addedIn is what one block of the platform holds. Notes to an assistant and
// the number of the call are left out.
func addedIn(c mcp.Content) []Added {
	text, ok := c.(*mcp.TextContent)
	if !ok {
		return nil
	}
	var parts map[string]any
	if json.Unmarshal([]byte(text.Text), &parts) != nil {
		return []Added{{Key: "note", Title: "A note", Value: text.Text}}
	}
	out := []Added{}
	for key, value := range parts {
		if title := addedTitles[key]; title != "" {
			out = append(out, Added{Key: key, Title: title, Value: value})
		}
	}
	slices.SortFunc(out, func(a, b Added) int { return -strings.Compare(a.Key, b.Key) })
	return out
}

// refused says why a call did not work.
func (t *trial) refused(res *mcp.CallToolResult, out *TryAnswer) {
	var is struct {
		Error struct {
			Code     string `json:"code"`
			Category string `json:"category"`
			Message  string `json:"message"`
			Hint     string `json:"hint"`
		} `json:"error"`
	}
	out.Outcome, out.Reason = outcomeFailed, "tool"
	if read(res.StructuredContent, &is) && is.Error.Category != "" {
		out.Reason, out.Message, out.Hint = callnumbers.ReasonOf(is.Error.Category), is.Error.Message, is.Error.Hint
	}
	if out.Message == "" {
		out.Message = firstText(res)
	}
	switch out.Reason {
	case reasonApproval:
		out.Outcome = outcomeHeld
	case reasonPersona:
		out.Outcome = outcomeRefused
		out.Message = cmp.Or(t.mayNot(), out.Message)
	}
}

func firstText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok && text.Text != "" {
			return text.Text
		}
	}
	return "The tool reported an error and gave no reason."
}

// mayNot names the rule of the persona that refused the call.
func (t *trial) mayNot() string {
	if t.as == nil {
		return ""
	}
	name := cmp.Or(t.as.DisplayName, t.as.Name)
	if !persona.NewToolFilter(nil).WhyAllowed(t.as, t.tool).Allowed {
		return "Persona “" + name + "” may not use " + t.tool + "."
	}
	if connection, _ := t.args["connection"].(string); connection != "" {
		return "Persona “" + name + "” may not use the connection “" + connection + "”."
	}
	return "Persona “" + name + "” may not use the connection of this tool."
}
