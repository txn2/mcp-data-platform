// Package chatwire assembles chats (#3602, #3603, #3605) from the platform: who opens
// which project, where the files of a chat are kept, what is told to whom, and the
// routes and the tool.
package chatwire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/chat/chathttp"
	"github.com/txn2/mcp-data-platform/internal/chat/chatsweep"
	"github.com/txn2/mcp-data-platform/internal/chat/chattool"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectpagewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectwire"
	"github.com/txn2/mcp-data-platform/internal/live"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/internal/portal/discussion"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Chats is the chats of one server, empty until Mount.
type Chats struct{ svc atomic.Pointer[chat.Service] }

// Build returns the chats and has every notice of one judged by them before it is
// sent. That is asked for before the first is sent, which is before the portal that
// the chats are made from is there: until then none is, and each waits.
func Build(notify *notifydelivery.Handle) *Chats {
	c := &Chats{}
	notify.TellOnly(c.mayTell)
	return c
}

var errNotReady = errors.New("the chats are not ready")

func (c *Chats) mayTell(ctx context.Context, n notification.Notification) (bool, error) {
	if n.Payload.Kind != notification.KindChat {
		return true, nil
	}
	svc := c.svc.Load()
	if svc == nil {
		return false, errNotReady
	}
	return svc.MayTell(ctx, n)
}

// MayHear reports whether the caller on ctx may know that a chat changed.
func (c *Chats) MayHear(ctx context.Context, id string) (bool, error) {
	if c == nil || c.svc.Load() == nil {
		return false, nil
	}
	svc := c.svc.Load()
	return svc.MayHear(ctx, id)
}

// Deps is what the portal has when it mounts the chats.
type Deps struct {
	Wrap       func(http.Handler) http.Handler
	Notify     *notifydelivery.Handle
	Discussion *discussion.Service
	// Live says to every replica who is writing.
	Live *live.Hub
	// Search finds the messages of project chats beside everything else.
	Search *knowledge.Router
	// Portal is the portal areas a person with these roles opens.
	Portal func(roles []string) persona.PortalAccess
}

// Mount makes the chats and serves them. Without a database there are none.
func (c *Chats) Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	if c == nil || p.DB() == nil || d.Live == nil {
		return
	}
	cfg := p.Config()
	of := &projects{
		svc: &project.Service{Repo: projectstore.New(p.DB())}, as: projectwire.As(p), reg: p.PersonaRegistry(), portal: d.Portal,
		admin: p.PersonaRegistry().AdminRule(cfg.Admin.Persona),
	}
	svc := chat.New(chat.Config{
		DB: p.DB(), People: projectpagewire.Directory(p), Notify: d.Notify.Enqueuer(), PortalBase: cfg.Portal.PublicBaseURL, Writing: d.Live,
		Projects: of,
		Seal:     sealer(p), Store: store(p), Library: library(d.Discussion, mux), KeptDays: cfg.Portal.ChatRetentionDays,
	})
	c.svc.Store(svc)
	(&chathttp.API{Chats: svc}).Mount(mux, d.Wrap)
	tool := &chattool.Tool{Portal: portalcall.Client{Handler: mux}, PortalBase: cfg.Portal.PublicBaseURL, NotInRuns: runrefusal.Reason(chattool.ToolName, nil)}
	tool.Register(p.MCPServer())
	platform.SessionNotices(p).SetChats(tool.WithNew)
	d.Search.AddTopics(finds(svc, of, cfg.Portal.PublicBaseURL))
	p.AddSweeps(retention.Chats(retention.Days(cfg.Portal.DeletedRetentionDays, retention.DefaultDeletedRetentionDays), cfg.Portal.ChatRetentionDays, sweeper(p, d.Discussion).Run)...)
}

// finds answers a search with the messages of General and the project chats its caller opens:
// nothing for an automation, and for whom the portal does not show chats.
func finds(chats *chat.Service, of *projects, base string) knowledge.TopicSearch {
	return func(ctx context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
		if pc := middleware.GetPlatformContext(ctx); pc != nil && pc.Source == middleware.SourceScript || selfcall.ByRun(ctx) {
			return nil, nil
		}
		if !of.talks(project.Actor{Roles: q.Caller.Roles, Admin: of.admin(q.Caller.Roles)}) {
			return nil, nil
		}
		found, err := chats.InProjects(ctx, q.Caller.Email, q.Intent, q.Limit)
		if err != nil {
			return nil, fmt.Errorf("the messages of project chats: %w", err)
		}
		out := make([]knowledge.Hit, 0, len(found))
		for i, f := range found {
			out = append(out, messageHit(f, i, base))
		}
		return out, nil
	}
}

// messageHit is a message as search answers it at rank, 0 the first.
func messageHit(f chat.Found, rank int, base string) knowledge.Hit {
	in := "the chat of the project " + f.Chat.Name
	if f.Chat.Kind == chat.KindGeneral {
		in = "the channel " + f.Chat.Name
	}
	h := knowledge.Hit{
		Text:   f.Excerpt + "\nMessage in " + in + "; read it with manage_chat command=read chat=" + f.Chat.ID + " message=" + f.Message.ID,
		Source: knowledge.SourceFeedback, Ref: f.Message.ID, Score: 1 / float64(rank+1), Match: knowledge.MatchText, Names: []string{f.Excerpt},
		CapturedBy: f.Message.By.Email,
	}
	if base != "" {
		h.PortalURL = strings.TrimRight(base, "/") + "/portal" + chat.PagePath(f.Chat.ID, f.Message.ID)
	}
	return h
}

// Close ends what the chats keep running.
func (c *Chats) Close() {
	if svc := c.svc.Load(); svc != nil {
		svc.Close()
	}
}

// sealer is the platform's own encryption, nil where no key is set.
func sealer(p *platform.Platform) chat.Sealer {
	if e := p.RestEncryptor(); e != nil && e.Enabled() {
		return e
	}
	return nil
}

// store is the portal's object storage, where the files of chats between people are
// kept, encrypted.
func store(p *platform.Platform) chat.Store {
	blobs, cfg := p.PortalS3Client(), p.Config()
	if blobs == nil || cfg.Portal.S3Bucket == "" {
		return chat.Store{}
	}
	return chat.Store{
		Objects: blobs, Bucket: cfg.Portal.S3Bucket, Prefix: strings.TrimSuffix(cfg.Portal.S3Prefix, "/"),
		Scan: admits(filescan.New(p.DB(), cfg.FileScan).Admit),
	}
}

// admits is scan with its refusal as one of a chat.
func admits(scan func(ctx context.Context, source string, data []byte) error) func(context.Context, string, []byte) error {
	return func(ctx context.Context, source string, data []byte) error {
		err := scan(ctx, source, data)
		if no, ok := errors.AsType[*filescan.RefusedError](err); ok {
			return &chat.RefusedError{Status: http.StatusUnprocessableEntity, Msg: no.Error()}
		}
		return err
	}
}

// sweeper erases what the chats do not keep any longer, where library and store keep it.
func sweeper(p *platform.Platform, d *discussion.Service) *chatsweep.Sweeper {
	of := &chatsweep.Sweeper{DB: p.DB()}
	if d != nil {
		of.Resource = d.Erase
	}
	if blobs, bucket := p.PortalS3Client(), p.Config().Portal.S3Bucket; blobs != nil && bucket != "" {
		of.Object = func(ctx context.Context, key string) error { return blobs.DeleteObject(ctx, bucket, key) }
	}
	return of
}

// library is the projects' Resources, nil where there are none.
func library(d *discussion.Service, mux http.Handler) chat.Library {
	if d == nil {
		return nil
	}
	return &files{discussion: d, portal: mux}
}
