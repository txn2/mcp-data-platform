import { useState } from "react";

import { useAttributeGroups, useAttributeSwitches, type AttributeChanges, type AttributeGroup } from "@/api/portal/hooks/attributes";
import { Note } from "@/components/ui/say";
import { AttributeField } from "./AttributeFields";
import { refusedAttribute, sentEntries, type Draft } from "./attributeDraft";
import { attributeRef } from "./attributeFormat";

// The attributes a form fills in for something that is not there yet: a
// project, an epic or a work item.

/** The attribute that the server's sentence is about. */
function refusedIn(groups: AttributeGroup[], refused: string): string | undefined {
  return groups.flatMap((g) => {
    const key = refusedAttribute(refused, { attributes: g.attributes.map((a) => ({ ...a, values: [] })) });
    return key ? [attributeRef(g.key, key)] : [];
  })[0];
}

/** The values that were filled in, as the server reads them. */
function filled(group: AttributeGroup, draft: Draft): Record<string, unknown> {
  const set = group.attributes.map((a) => [a.key, sentEntries(a, draft[attributeRef(group.key, a.key)] ?? [])] as const);
  return Object.fromEntries(set.filter(([, v]) => v !== null));
}

function allFilled(groups: AttributeGroup[], draft: Draft): { attributes?: AttributeChanges } {
  const attributes = Object.fromEntries(groups.map((g) => [g.key, filled(g, draft)] as const).filter(([, values]) => Object.keys(values).length > 0));
  return Object.keys(attributes).length > 0 ? { attributes } : {};
}

/** The fields of the groups that a new thing carries, and what they send. `error` is what the server said to the last try. */
export function useNewAttributes(groups: AttributeGroup[], error: Error | null) {
  const [draft, setDraft] = useState<Draft>({});
  const refused = error?.message ?? "";
  const wrong = refused ? refusedIn(groups, refused) : undefined;
  return {
    touched: Object.values(draft).some((d) => d.some((e) => e.text)),
    sent: () => allFilled(groups, draft),
    /** What the server said, where it does not stand at one of the fields. */
    failure: (title: string, after = "") => refused !== "" && wrong === undefined && <Note tone="error" title={title}>{refused}{after}</Note>,
    fields: groups.map((g) => <GroupFields key={g.key} group={g} draft={draft} wrong={wrong} refused={refused} onChange={(ref, entries) => setDraft((d) => ({ ...d, [ref]: entries }))} />),
  };
}

/** The groups that are on for the epics or the work items of a project. */
export function useWorkGroups(project: string, kind: "epic" | "work_item"): AttributeGroup[] {
  const groups = useAttributeGroups(kind).data ?? [];
  const on = (useAttributeSwitches(project).data ?? []).filter((s) => s.kind === kind && s.on);
  // Only the attributes the reader sees in this project: one for its Leads can be read in another project that they lead.
  return groups.flatMap((g) => {
    const seen = on.find((s) => s.group === g.key)?.attributes.map((a) => a.key);
    return seen ? [{ ...g, attributes: g.attributes.filter((a) => seen.includes(a.key)) }] : [];
  });
}

function GroupFields({ group: g, draft, wrong, refused, onChange }: { group: AttributeGroup; draft: Draft; wrong?: string; refused: string; onChange: (ref: string, entries: Draft[string]) => void }) {
  return (
    <section aria-label={g.label} className="grid gap-5 border-t pt-4">
      <h3 className="font-semibold">{g.label}</h3>
      {g.attributes.filter((a) => !a.retired).map((a) => {
        const ref = attributeRef(g.key, a.key);
        const options = a.options?.filter((o) => !o.retired);
        return <AttributeField key={ref} attribute={{ ...a, options }} entries={draft[ref] ?? []} error={wrong === ref ? refused : undefined} onChange={(entries) => onChange(ref, entries)} />;
      })}
    </section>
  );
}
