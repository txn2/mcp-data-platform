import { Copy, Link, Pencil, Plug, Trash2 } from "lucide-react";

import type { OneConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionSettings } from "@/api/admin/hooks/connectionPage";
import { Person } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { FactRow, FactRows } from "@/components/reading/FactCard";
import { CollapsibleMarkdown } from "@/components/renderers/CollapsibleMarkdown";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyLink, copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { InnerLink } from "./InnerLink";
import { pageOf } from "./words";

type Go = (path: string) => void;

/** The description of an API that its calls are matched with. */
function DescribedBy({ connection: c, go }: { connection: OneConnection; go: Go }) {
  const config = useConnectionSettings(c).data?.config;
  const id = config?.catalog_id;
  if (typeof id === "string" && id) return <FactRow label="API description"><InnerLink to={`/admin/api-catalogs/${encodeURIComponent(id)}`} go={go}>{id}</InnerLink></FactRow>;
  return config && c.kind === "api" ? <FactRow label="API description">None</FactRow> : null;
}

/** What it is for: assistants read it to choose the right connection. */
function Description({ connection: c }: { connection: OneConnection }) {
  if (c.description) return <CollapsibleMarkdown content={c.description} fadeFrom="from-card" />;
  return <p className="text-muted-foreground">No description.{c.can_change && " Assistants read it to choose the right connection."}</p>;
}

function InProjects({ projects = [], go }: { projects?: OneConnection["projects"]; go: Go }) {
  if (projects.length === 0) return <>None</>;
  return <>{projects.map((p) => <div key={p.id}><InnerLink to={`/projects/${encodeURIComponent(p.id)}`} go={go} className="md:min-h-6">{p.name}</InnerLink></div>)}</>;
}

/** What is known about a connection, beside whether it works. */
export function AboutConnection({ connection: c, go }: { connection: OneConnection; go: Go }) {
  return (
    <SectionCard title="About">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <Description connection={c} />
        <FactRows>
          {c.address && <FactRow label="Address">{c.address}</FactRow>}
          {(c.kind === "api" || c.kind === "graphql") && <DescribedBy connection={c} go={go} />}
          <FactRow label="Projects"><InProjects projects={c.projects} go={go} /></FactRow>
          {c.added_by && c.set_in === "portal" && <FactRow label="Added by"><Person email={c.added_by} /></FactRow>}
          {c.updated_at && <FactRow label="Changed"><When at={c.updated_at} /></FactRow>}
        </FactRows>
      </div>
    </SectionCard>
  );
}

/** Says where to change one that cannot be changed here. */
export function SetElsewhere({ connection: { set_in: where } }: { connection: OneConnection }) {
  if (where === "file") return <Note title="This connection is set in the configuration file of the server.">Change it there. It cannot be changed or deleted here.</Note>;
  if (where === "system") return <Note title="This connection belongs to the portal.">It cannot be changed or deleted here.</Note>;
  return null;
}

export function ConnectionActions({ connection: c, testing, onTest, onDelete, go }: { connection: OneConnection; testing: boolean; onTest: () => void; onDelete: () => void; go: Go }) {
  const cannot = { waiting: "A value is missing", sign_in: "Sign in first" }[c.state as string];
  return (
    <>
      {c.can_change && <Button type="button" variant="outline" onClick={() => go(pageOf(c, "edit"))}><Pencil aria-hidden />Edit</Button>}
      <ActionMenu
        label="More for this connection"
        groups={[[
          { id: "test", label: "Test it", icon: Plug, reason: testing ? "It is being tested." : cannot, onSelect: onTest },
          { id: "name", label: "Copy the name", icon: Copy, onSelect: () => copyText(c.name, "The name") },
          { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(pageOf(c))) },
        ]]}
        destructive={c.can_change ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: onDelete }] : undefined}
      />
    </>
  );
}
