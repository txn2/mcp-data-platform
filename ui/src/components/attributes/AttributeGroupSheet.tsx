import { useEffect, useRef, useState } from "react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { useChangeAttributes, useLabelsInUse, type AttributeChanges, type AttributeGroupView, type AttributeKind, type AttributeView } from "@/api/portal/hooks/attributes";
import { useName } from "@/api/portal/hooks/names";
import { CheckField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { SheetButtons } from "@/components/ui/sheet-buttons";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { AttributeField } from "./AttributeFields";
import { LastChanged, plainValue } from "./AttributeRead";
import { attributeRef, LABELED_TYPES, refusalText } from "./attributeFormat";
import { groupChanges, heldEntries, refusedAttribute, sentEntries, type Draft, type DraftEntry } from "./attributeDraft";

interface GroupProps {
  kind: AttributeKind;
  id: string;
  group: AttributeGroupView;
  version?: string;
  onClose: () => void;
}

const same = (a: AttributeView, b: DraftEntry[]) => JSON.stringify(sentEntries(a, heldEntries(a))) === JSON.stringify(sentEntries(a, b));
const sentNow = (a: AttributeView) => JSON.stringify([sentEntries(a, heldEntries(a)), a.values.some((v) => v.hidden)]);

/** What the attributes of a group held before, to be sent when a save is taken back. Nothing where a value cannot be read. */
function before(group: AttributeGroupView, keys: string[]): AttributeChanges | null {
  const was = group.attributes.filter((a) => keys.includes(a.key));
  if (was.some((a) => a.values.some((v) => v.hidden))) return null;
  return { [group.key]: Object.fromEntries(was.map((a) => [a.key, sentEntries(a, heldEntries(a))])) };
}

/** Changes the values of one group, saved together. `start` is the attribute the cursor stands in. */
export function AttributeGroupSheet({ kind, id, group, version, start, managers, onClose }: GroupProps & { start?: string; /** Who sees what others do not: "Leads only" */ managers: string }) {
  const change = useChangeAttributes(kind, id);
  // What the form was opened with: what somebody else saved since is told apart by it.
  const [opened, setOpened] = useState(() => Object.fromEntries(group.attributes.map((a) => [a.key, sentNow(a)])));
  const [draft, setDraft] = useState<Draft>({});
  const [clash, setClash] = useState<{ by?: string } | null>(null);
  const [refused, setRefused] = useState<{ key?: string; says: string } | null>(null);
  const by = useName(clash?.by) || clash?.by || "Someone else";
  const box = useRef<HTMLDivElement>(null);
  const draftOf = (a: AttributeView) => draft[attributeRef(group.key, a.key)];
  const changed = group.attributes.filter((a) => draftOf(a) && !same(a, draftOf(a)!));
  const theirs = group.attributes.filter((a) => clash && opened[a.key] !== sentNow(a)).map((a) => a.key);

  useEffect(() => {
    if (!start) return;
    box.current?.querySelector(`[data-attribute="${CSS.escape(start)}"]`)?.querySelector<HTMLElement>("input:not([type=hidden]), textarea, button, [tabindex='0']")?.focus();
  }, [start]);

  const put = (a: AttributeView, entries: DraftEntry[]) => {
    setDraft({ ...draft, [attributeRef(group.key, a.key)]: entries });
    if (refused?.key === a.key) setRefused(null);
  };
  const save = () => {
    if (changed.length === 0) {
      toast({ text: "No changes to save" });
      return onClose();
    }
    if (clash) setOpened(Object.fromEntries(group.attributes.map((a) => [a.key, sentNow(a)])));
    setClash(null);
    setRefused(null);
    const undo = before(group, changed.map((a) => a.key));
    change.mutate({ attributes: groupChanges({ ...group, attributes: changed }, draft), version }, {
      onSuccess: () => {
        onClose();
        toastWithUndo(changed.length === 1 ? `${changed[0]!.label} saved` : `${changed.length} values saved`, undo ? () => change.mutateAsync({ attributes: undo }) : undefined, () => undefined);
      },
      onError: (e) => {
        const since = changedSince(e);
        if (since) {
          setClash(since);
          return change.reread();
        }
        const says = refusalText(e, "Try again.");
        setRefused({ key: refusedAttribute(says, group), says });
      },
    });
  };
  const wrong = (a: AttributeView) => {
    if (refused?.key === a.key) return refused.says;
    if (!theirs.includes(a.key) || !draftOf(a)) return undefined;
    const now = a.values.map((v) => plainValue(a, v)).join(", ").slice(0, 80);
    return `${by} changed this while you were editing.${now ? ` The current value is “${now}”.` : " It is now empty."} Save again to use your value.`;
  };
  const elsewhere = clash && !changed.some((a) => theirs.includes(a.key));

  return (
    <Sheet
      open
      title={group.label}
      about={<LastChanged attributes={group.attributes} />}
      dirty={changed.length > 0}
      busy={change.isPending}
      onClose={onClose}
      onSubmit={save}
      failure={elsewhere ? <SavedElsewhere by={by} /> : refused && !refused.key && <Note tone="error" title="Your changes could not be saved">{refused.says}</Note>}
      footer={<SheetButtons busy={change.isPending} onClose={onClose}>Save</SheetButtons>}
    >
      <div ref={box} className="contents">
        {group.attributes.map((a) => (
          <div key={a.key} data-attribute={a.key} className="grid min-w-0 gap-1">
            <OneAttribute group={group.key} view={a} managers={managers} entries={draftOf(a)} error={wrong(a)} onChange={(entries) => put(a, entries)} />
          </div>
        ))}
      </div>
    </Sheet>
  );
}

const SavedElsewhere = ({ by }: { by: string }) => <Note tone="warn" title="These values were changed">{by} changed other values. Their changes are kept. Save again to add yours.</Note>;

/** What can be chosen, with a value of its own that is no longer offered. */
function optionsOf({ type, options = [], values }: AttributeView) {
  const gone = type === "choice" ? values.filter((v) => v.retired && !options.some((o) => o.key === v.value)) : [];
  return [...options, ...gone.map((v) => ({ key: String(v.value), label: `${v.text}, no longer available` }))];
}

function OneAttribute({ group, view, managers, entries, error, onChange }: { group: string; view: AttributeView; managers: string; entries?: DraftEntry[]; error?: string; onChange: (entries: DraftEntry[]) => void }) {
  // Read once for each answer, so that a box keeps its place while it is typed in.
  const [held, setHeld] = useState(() => ({ view, entries: heldEntries(view) }));
  if (held.view !== view) setHeld({ view, entries: heldEntries(view) });
  const labels = useLabelsInUse(attributeRef(group, view.key), Boolean(view.multiple) && LABELED_TYPES.includes(view.type));
  const hidden = view.values.some((v) => v.hidden);
  const untouched = !entries;
  return (
    <>
      <AttributeField attribute={{ ...view, options: optionsOf(view) }} entries={entries ?? held.entries} required={false} labels={labels.data} error={error} onChange={onChange} />
      {hidden && untouched && <p className="text-xs"><b>This value is a connection you do not have access to.</b> It is kept unless you select another one.</p>}
      {view.visibility === "managers" && <p className="text-xs text-muted-foreground">{managers}</p>}
      {view.missing && untouched && <p className="text-xs text-muted-foreground">Required. You can save the other values without it.</p>}
    </>
  );
}

function whatHappens(n: number, clear: boolean): string {
  if (n === 0) return "The group has no values.";
  const its = `Its ${plural(n, "value")} ${n === 1 ? "is" : "are"}`;
  return clear ? `${its} deleted.` : `${its} kept and ${n === 1 ? "is" : "are"} shown again if you add the group again.`;
}

/** Takes a group off a thing. Its values stay for when it is added again, unless they are cleared too. */
export function RemoveGroupSheet({ kind, id, group, onClose }: GroupProps) {
  const change = useChangeAttributes(kind, id);
  const [clear, setClear] = useState(false);
  const n = group.held;
  const send = () => change.mutate({ remove_group: group.key, ...(clear && { clear_values: true }) }, {
    onSuccess: () => {
      onClose();
      toastWithUndo(`“${group.label}” removed${clear ? "and its values deleted" : ""}`, clear ? undefined : () => change.mutateAsync({ add_group: group.key }), () => undefined);
    },
  });
  return (
    <Sheet
      open
      kind="small"
      title={`Remove “${group.label}”?`}
      busy={change.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={change.error && <Note tone="error" title="The group could not be removed">{refusalText(change.error, "Try again.")}</Note>}
      footer={<SheetButtons danger={clear} busy={change.isPending} doing="Removing…" onClose={onClose}>Remove</SheetButtons>}
    >
      <p>{whatHappens(n, clear)}</p>
      {n > 0 && <CheckField label={n === 1 ? "Also delete its value" : `Also delete its ${n} values`} help="This cannot be undone." value={clear} onChange={setClear} />}
    </Sheet>
  );
}
