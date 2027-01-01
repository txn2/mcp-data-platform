package threadreach

import (
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Target is what a thread is about: its kind, and the id of the one thing of
// that kind, empty for the standalone channel.
type Target struct{ Kind, ID string }

// TargetOf is what t is about, and whether t says so properly: it carries the
// one id of its kind and no other, or none for the standalone channel. A thread
// that names no kind is about what its id is of.
func TargetOf(t *threads.Thread) (Target, bool) {
	out, named := Target{Kind: t.TargetType}, 0
	for _, one := range []Target{
		{portaldomain.TargetTypeAsset, t.AssetID},
		{portaldomain.TargetTypeCollection, t.CollectionID},
		{portaldomain.TargetTypePrompt, t.PromptID},
		{portaldomain.TargetTypeKnowledgePage, t.KnowledgePageID},
		{portaldomain.TargetTypeProject, t.ProjectID},
	} {
		if one.ID == "" {
			continue
		}
		named++
		if out.Kind == "" || out.Kind == one.Kind {
			out = one
		}
	}
	if t.TargetType == portaldomain.TargetTypeStandalone {
		return out, named == 0
	}
	return out, named == 1 && out.ID != ""
}

// Listed is the one target a list of threads is scoped to, the standalone channel
// only where the filter names it.
func Listed(f threads.ThreadFilter) (Target, bool) {
	about := threads.Thread{AssetID: f.AssetID, CollectionID: f.CollectionID, PromptID: f.PromptID, KnowledgePageID: f.KnowledgePageID, ProjectID: f.ProjectID}
	if f.TargetType == portaldomain.TargetTypeStandalone {
		about.TargetType = f.TargetType
	}
	return TargetOf(&about)
}
