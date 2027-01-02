// Package chattool is manage_chat (#3605): a person's assistant reads and writes the
// chats that the person has in the portal. Every command asks the portal's own routes
// inside this process (internal/portalcall), so who opens a chat, what is told to whom
// and the words of a refusal are the routes'.
//
// What is the tool's own is how an assistant names a chat: by its id, by the people in
// it or by its project. A name that fits two people is never guessed at.
package chattool

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/chat/asker"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolName is the tool's name.
const ToolName = "manage_chat"

// Tool is the registered tool.
type Tool struct {
	// Portal serves the portal's routes.
	Portal portalcall.Client
	// PortalBase is the portal's address, "" for answers without links.
	PortalBase string
	// NotInRuns is what a script that calls the tool is told.
	NotInRuns string
}

// Register adds manage_chat to the server.
func (t *Tool) Register(server *mcp.Server) {
	if server == nil {
		return
	}
	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolName,
		Title:       "Chat",
		Description: description,
		InputSchema: schema(),
		Annotations: toolkit.WriteAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
		return t.handle(ctx, req, in)
	})
}

// handle runs one command for the person who is signed in, and says to the routes that
// an assistant asks.
func (t *Tool) handle(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
	pc := middleware.GetPlatformContext(ctx)
	if inScript(pc) {
		return failed(t.NotInRuns)
	}
	run, ok := t.commands()[in.Command]
	if !ok {
		return failed("command is one of " + strings.Join(commandNames, ", "))
	}
	via := asker.Via{Client: clientOf(req), GoesOn: in.GoOn}
	if pc != nil {
		via.AuthType, via.KeyID = pc.AuthType, pc.APIKeyID
	}
	out, err := run(asker.WithVia(ctx, via), in)
	if err != nil {
		return failed(err.Error())
	}
	if done, ok := out.(*mcp.CallToolResult); ok {
		return done, nil, nil
	}
	data, err := wirejson.Marshal(out)
	if err != nil {
		return failed("the answer could not be written: " + err.Error())
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}

// inScript reports whether a script makes the call, which reads and writes no chat. A
// draft is one too, though it is signed in as the person who runs it.
func inScript(pc *middleware.PlatformContext) bool {
	return pc != nil && pc.Source == middleware.SourceScript
}

func failed(msg string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}, nil, nil
}

// clientNames is what people call the assistants whose programs name themselves
// otherwise.
var clientNames = map[string]string{"claude-ai": "Claude", "claude-code": "Claude Code"}

// clientOf is what the assistant calls itself, "" where it does not say. It is what the
// assistant says of itself, and it decides nothing.
func clientOf(req *mcp.CallToolRequest) string {
	if req == nil {
		return ""
	}
	info := req.ClientInfo()
	if info == nil {
		return ""
	}
	return cmp.Or(info.Title, clientNames[info.Name], info.Name)
}

type command func(ctx context.Context, in Input) (any, error)

func (t *Tool) commands() map[string]command {
	return map[string]command{
		cmdList: t.list, cmdRead: t.read, cmdSearch: t.search, cmdSend: t.send, cmdEdit: t.edit, cmdDelete: t.remove,
		cmdReact: t.react, cmdMarkRead: t.markRead, cmdAbout: t.about, cmdReadFile: t.readFile,
	}
}

// say is a refusal of the tool's own.
func say(msg string) error { return errors.New(msg) }

// get asks a route that reads.
func get[T any](ctx context.Context, t *Tool, path string) (T, error) {
	return put[T](ctx, t, http.MethodGet, path, nil)
}

// put asks a route that writes and answers.
func put[T any](ctx context.Context, t *Tool, method, path string, body any) (T, error) {
	var out T
	err := t.Portal.Do(ctx, portalcall.Call{Method: method, Path: path, Body: body}, &out)
	return out, err
}

// do asks a route that answers nothing.
func (t *Tool) do(ctx context.Context, method, path string, body any) error {
	err := t.Portal.Do(ctx, portalcall.Call{Method: method, Path: path, Body: body}, nil)
	if no, ok := errors.AsType[*portalcall.RefusedError](err); ok && no.Status == http.StatusNoContent {
		return nil
	}
	return err
}

// limited is how many of a list are answered.
func limited(asked int) int {
	if asked <= 0 {
		return usual
	}
	return min(asked, most)
}

// newest keeps the last n of what is ordered from the oldest to the newest.
func newest[T any](all []T, n int) (kept []T, more bool) {
	if len(all) <= n {
		return all, false
	}
	return slices.Clone(all[len(all)-n:]), true
}
