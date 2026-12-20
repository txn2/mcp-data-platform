import { ChevronRight } from "lucide-react";

import type { AttributeKind } from "@/api/portal/hooks/attributes";
import type { SearchHit } from "@/api/portal/types";
import { KINDS } from "@/components/attributes/attributeFormat";
import { UrnBadge, uniqueUrns } from "@/components/knowledge/UrnBadge";
import { DrawerShell } from "@/components/patterns/DrawerShell";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

// Human labels for the federated sources the unified search returns, so the
// grouped result set reads in product language rather than provider keys.
const SOURCE_LABELS: Record<string, string> = {
  catalog: "Catalog",
  governance: "Glossary, tags and domains",
  knowledge_pages: "Knowledge pages",
  memory: "Memory",
  insights: "Insights",
  assets: "Assets",
  prompts: "Prompts",
  scripts: "Scripts",
  calls: "Queries and API calls",
  sessions: "Sessions",
  endpoints: "API endpoints",
  connections: "Connections",
  attributes: "Attributes",
};

export function sourceLabel(source: string): string {
  return SOURCE_LABELS[source] ?? source;
}

// Sources the hub can open to a detail surface, and the action label. Sources
// absent here (endpoints, connections) have no portal viewer, so their drawer
// shows metadata only.
const OPEN_ACTIONS: Record<string, string> = {
  assets: "Open asset",
  prompts: "Open prompt",
  knowledge_pages: "Open page",
  memory: "View in Memory",
  insights: "View in Insights",
  calls: "Open call",
  sessions: "Open session",
  catalog: "Open in catalog",
  governance: "Open in catalog",
};

export function HitRow({ hit, onClick }: { hit: SearchHit; onClick: () => void }) {
  return (
    <Button
      type="button"
      variant="outline"
      onClick={onClick}
      className="h-auto w-full items-start justify-between gap-2 whitespace-normal px-3 py-3 text-left font-normal hover:border-primary/40"
    >
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex items-start justify-between gap-2">
          <p className="text-sm">{hit.text}</p>
          {hit.status && (
            <Badge variant="muted" className="shrink-0 text-[11px]">
              {hit.status}
            </Badge>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
          <span className="max-w-[18rem] truncate font-mono" title={hit.ref}>
            {hit.ref}
          </span>
          {uniqueUrns(hit.entity_urns)
            .slice(0, 2)
            .map((urn) => (
              <UrnBadge key={urn} urn={urn} />
            ))}
        </div>
      </div>
      <ChevronRight className="mt-0.5 shrink-0 text-muted-foreground" />
    </Button>
  );
}

/** THROUGH splits what an item matched from the project it has the value through. */
const THROUGH = ", through ";

// AttributeHit is an item found by what it holds (#3156): its kind, its name,
// which opens it, and the values that matched, on the item itself or through
// its project.
export function AttributeHit({ hit, onOpen }: { hit: SearchHit; onOpen: () => void }) {
  const kind = KINDS[hit.dimension as AttributeKind];
  return (
    <div className="space-y-2 rounded-xl border bg-card p-4 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        {kind && <Badge variant="muted">{kind.one}</Badge>}
        <button type="button" className="text-left font-medium text-primary hover:underline" onClick={onOpen}>
          {hit.text}
        </button>
      </div>
      {(hit.matched ?? []).map((m) => {
        const at = m.lastIndexOf(THROUGH);
        return (
          <p key={m} className="flex flex-wrap items-center gap-2 text-xs">
            <span className="rounded-full bg-primary/10 px-2.5 py-0.5 text-primary">{at < 0 ? m : m.slice(0, at)}</span>
            {at >= 0 && <span className="text-muted-foreground">through {m.slice(at + THROUGH.length)}</span>}
            {at < 0 && kind && hit.dimension !== "project" && <span className="text-muted-foreground">on the {kind.noun} itself</span>}
          </p>
        );
      })}
    </div>
  );
}

// HitDetailDrawer shows a result's metadata in a right slide-over and, when the
// source has a portal surface, a button to open the full item.
export function HitDetailDrawer({
  hit,
  onClose,
  onOpen,
}: {
  hit: SearchHit;
  onClose: () => void;
  onOpen: (hit: SearchHit) => void;
}) {
  const openLabel = OPEN_ACTIONS[hit.source];
  return (
    <DrawerShell
      title={sourceLabel(hit.source)}
      onClose={onClose}
      footer={
        openLabel && (
          <Button className="w-full" onClick={() => onOpen(hit)}>
            {openLabel}
          </Button>
        )
      }
    >
      <h3 className="text-base font-semibold">{hit.text}</h3>
      <dl className="space-y-3 text-sm">
        <div>
          <dt className="text-xs text-muted-foreground">Reference</dt>
          <dd className="break-all font-mono text-xs">{hit.ref}</dd>
        </div>
        {hit.status && (
          <div>
            <dt className="text-xs text-muted-foreground">Status</dt>
            <dd>{hit.status}</dd>
          </div>
        )}
        {hit.dimension && (
          <div>
            <dt className="text-xs text-muted-foreground">Category</dt>
            <dd>{hit.dimension}</dd>
          </div>
        )}
        {uniqueUrns(hit.entity_urns).length > 0 && (
          <div>
            <dt className="text-xs text-muted-foreground">Linked entities</dt>
            <dd className="flex flex-wrap gap-1">
              {uniqueUrns(hit.entity_urns).map((urn) => (
                <UrnBadge key={urn} urn={urn} />
              ))}
            </dd>
          </div>
        )}
      </dl>
      {!openLabel && (
        <p className="text-xs text-muted-foreground">
          This result does not have a detail page in the portal.
        </p>
      )}
    </DrawerShell>
  );
}
