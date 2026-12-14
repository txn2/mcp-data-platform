package notifylayer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// accessShare gives the people a publish names view access to the asset when
// the caller could have shared it with them. The default for people (#3044).
const accessShare = "share"

// reasonCannotOpen is why a person a publish names is not told of the asset.
const reasonCannotOpen = "they cannot open the asset"

// peopleAccess reads the access parameter of a publish to people.
func peopleAccess(in string) (string, error) {
	switch v := strings.TrimSpace(in); v {
	case "":
		return accessShare, nil
	case accessShare, accessExisting:
		return v, nil
	case accessSignedIn, accessPublic:
		return "", fmt.Errorf("access %s posts a link to a channel; with people, use %s or %s", v, accessShare, accessExisting)
	default:
		return "", fmt.Errorf("access %q must be %s or %s with people", in, accessShare, accessExisting)
	}
}

// audience is who a publish reaches, and the shares it made to reach them,
// which a publish that reaches nobody revokes again.
type audience struct {
	to      []notifypeople.To
	notSent []notification.PersonNotSent
	created []string
	// withheld says why access was not given to someone who lacked it, when
	// the caller asked for it.
	withheld error
}

// publishToPeople sends a portal asset to people by name: its title, its
// excerpt and the link to its page, to those who can open it.
func (h *Handle) publishToPeople(ctx context.Context, input notifyInput, names []string) (*mcp.CallToolResult, any, error) {
	c := h.resolveCaller(ctx)
	from, err := h.mayMessage(ctx, c)
	if err != nil {
		return refused(err)
	}
	if err := refuseChannelFields(input); err != nil {
		return refused(err)
	}
	mode, err := h.publishMode(input.Access)
	if err != nil {
		return refused(err)
	}
	by := publisher{caller: c, from: from}
	ask, err := h.publishRequest(ctx, input, names, by)
	if err != nil {
		return refused(err)
	}
	who, err := h.audienceFor(ctx, ask.asset, ask.people, audienceRequest{publisher: by, mode: mode})
	if err != nil {
		return refused(err)
	}
	result, err := h.enqueuePeople(ctx, notifypeople.Send{
		To: who.to, NotSent: who.notSent, Document: ask.doc, AssetID: ask.asset.ID, AssetVersion: ask.asset.CurrentVersion,
	}, from, input.RepeatAfter)
	if err != nil || result.Queued == 0 {
		h.withdrawShares(ctx, who.created)
	}
	if err != nil {
		return refused(err)
	}
	result.Access = mode
	if who.withheld != nil {
		result.Detail = fmt.Sprintf("%s; nobody was given access: %v", result.Detail, who.withheld)
	}
	return toolkit.JSONResult(result), nil, nil
}

// publishMode reads how a publish to people gives access, refused where
// nothing can tell who opens an asset.
func (h *Handle) publishMode(access string) (string, error) {
	if h.cfg.CanOpen == nil {
		return "", errors.New("this deployment cannot tell who can open an asset, so it is not published to people")
	}
	return peopleAccess(access)
}

// publisher is who publishes: the caller, and the person it is from.
type publisher struct {
	caller caller
	from   sender
}

// peoplePublish is what a publish to people names: the asset, the people and
// the message.
type peoplePublish struct {
	asset  *portaldomain.Asset
	people []string
	doc    notification.Document
}

// publishRequest reads what a publish to people names. Everything that can
// refuse it comes before the first share.
func (h *Handle) publishRequest(ctx context.Context, input notifyInput, names []string, by publisher) (ask peoplePublish, err error) {
	if ask.asset, err = h.readableAsset(ctx, input.Asset, by.caller); err != nil {
		return ask, err
	}
	if ask.people, err = h.resolvePeople(ctx, names, by.from); err != nil {
		return ask, err
	}
	ask.doc, err = h.peopleDocument(ctx, ask.asset, input)
	return ask, err
}

// peopleDocument is the message a publish to people carries.
func (h *Handle) peopleDocument(ctx context.Context, asset *portaldomain.Asset, input notifyInput) (notification.Document, error) {
	if _, err := parseRepeatAfter(input.RepeatAfter); err != nil {
		return notification.Document{}, err
	}
	doc, err := h.documentFromAsset(ctx, asset, input.Message, h.assetLink(asset.ID))
	if err != nil {
		return notification.Document{}, err
	}
	doc.Key = strings.TrimSpace(input.Key)
	stamp(ctx, &doc, notification.DocumentScriptPublished, notification.DocumentNotifyPublished)
	return doc, nil
}

// audienceRequest is who publishes, and how their publish gives access.
type audienceRequest struct {
	publisher
	mode string
}

// audienceFor decides who can be told of the asset: everyone who can open it
// now, and, for access=share, everyone the caller could share it with, who is
// given view access. Nobody's existing permission changes.
func (h *Handle) audienceFor(ctx context.Context, asset *portaldomain.Asset, people []string, req audienceRequest) (audience, error) {
	open := make([]bool, len(people))
	_ = each(ctx, len(people), func(ctx context.Context, i int) error {
		open[i] = h.opens(ctx, asset, people[i], req)
		return nil
	})
	var withheld error
	if req.mode == accessShare {
		withheld = h.canGive(asset, req.caller)
	}
	give := req.mode == accessShare && withheld == nil
	var out audience
	if give {
		ids, err := h.giveAll(ctx, asset, people, open, req.caller)
		if err != nil {
			return audience{}, err
		}
		out.created = ids
	}
	for i, addr := range people {
		switch {
		case open[i]:
			out.to = append(out.to, notifypeople.To{Address: addr, Access: notifypeople.AccessHeld})
		case give:
			out.to = append(out.to, notifypeople.To{Address: addr, Access: notifypeople.AccessGiven})
		default:
			out.notSent = append(out.notSent, notification.PersonNotSent{Person: addr, Reason: reasonCannotOpen})
			out.withheld = withheld
		}
	}
	return out, nil
}

// giveAll gives view access to each person who cannot open the asset yet, and
// answers the shares it made. One that fails takes the others back, so a
// publish that is refused leaves no access behind.
func (h *Handle) giveAll(ctx context.Context, asset *portaldomain.Asset, people []string, open []bool, c caller) ([]string, error) {
	made := make([]string, len(people))
	err := each(ctx, len(people), func(ctx context.Context, i int) error {
		if open[i] {
			return nil
		}
		id, err := h.give(ctx, asset, people[i], c)
		made[i] = id
		return err
	})
	ids := slices.DeleteFunc(made, func(id string) bool { return id == "" })
	if err != nil {
		h.withdrawShares(ctx, ids)
		return nil, err
	}
	return ids, nil
}

// opens reports whether a person can open the asset now. The sender was just
// found able to read it.
func (h *Handle) opens(ctx context.Context, asset *portaldomain.Asset, addr string, req audienceRequest) bool {
	return addr == req.from.address || h.cfg.CanOpen(ctx, addr, asset.ID)
}

// canGive is why the caller may not give people access to the asset, the rule
// a share made any other way is held to, or nil when they may.
func (h *Handle) canGive(asset *portaldomain.Asset, c caller) error {
	if h.cfg.Grants == nil || h.maySharePost(asset, c) != nil {
		return errors.New("only the asset's owner can give it, when their persona may share")
	}
	return nil
}

// give shares the asset with one person to view, returning the share when
// this call made it, or may have made it before failing.
func (h *Handle) give(ctx context.Context, asset *portaldomain.Asset, addr string, c caller) (string, error) {
	share, err := portaldomain.BuildShare(portaldomain.ShareTarget{AssetID: asset.ID}, c.email,
		portaldomain.ShareSpec{RecipientEmail: addr, Permission: string(portaldomain.PermissionViewer)})
	if err != nil {
		return "", fmt.Errorf("giving %s access failed; nobody was sent this", addr)
	}
	made := share.ID
	res, err := assetshare.Grant(ctx, h.cfg.Grants, &share, false)
	if err != nil {
		return made, fmt.Errorf("giving %s access failed; nobody was sent this", addr)
	}
	if res.Outcome != assetshare.Created {
		return "", nil
	}
	return made, nil
}

// withdrawShares revokes the shares a publish made when it reached nobody, so
// nobody keeps access to something they were never told of.
func (h *Handle) withdrawShares(ctx context.Context, ids []string) {
	for _, id := range ids {
		_ = h.cfg.Shares.Revoke(context.WithoutCancel(ctx), id)
	}
}
