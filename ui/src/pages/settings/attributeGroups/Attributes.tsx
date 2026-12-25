import { useRef, useState, type ReactNode } from "react";
import { Plus, Tag } from "lucide-react";

import { useDeleteGroup, useOrderAttributes, useOrderGroups, useSaveAttribute, type AlikeName, type CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import { readSection } from "@/api/admin/hooks/settingSections";
import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { useFocusAfter } from "@/lib/boardFocus";
import { saySaveFailed } from "@/lib/detail";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Section } from "../section/Section";
import { useListSection } from "../section/useListSection";
import { AttributeSheet } from "./AttributeSheet";
import { draftOf, inputOf } from "./attributeDraft";
import { GroupCard, type GroupActs } from "./GroupCard";
import { GroupSheet } from "./GroupSheet";
import { SortableList } from "./Sortable";
import { found, held, moved, sayDelete } from "./words";

interface Listed {
  groups: CatalogGroup[];
}

type Open = { what: "group"; group?: CatalogGroup } | { what: "attribute"; group: CatalogGroup; attribute?: AttributeDefinition } | null;
type Asked = { what: "delete"; group: CatalogGroup } | { what: "retire"; group: CatalogGroup; attribute: AttributeDefinition } | null;
type VersionOf = (group: string) => string | undefined;

/** With this many attributes in all, the first group starts open. */
const FEW = 16;
const SEARCHED_FROM = 10;

export function Attributes() {
  const s = useListSection<Listed>("attributes");
  return (
    <Section of={s} title="Attributes" about="Details that people fill in on projects and other work, such as a billing code. Lists can be filtered and searched by them.">
      {({ groups = [] }) => <Catalog groups={groups} still={s.still} versionOf={s.versionOf} />}
    </Section>
  );
}

const ownOf = (groups: CatalogGroup[]) => groups.filter((g) => !g.builtin);
const countOf = (groups: CatalogGroup[]) => groups.reduce((sum, g) => sum + g.attributes.length, 0);

/** What a name in use opens: the group, or the attribute in it. */
function named(groups: CatalogGroup[], n: AlikeName): Open {
  const group = ownOf(groups).find((g) => g.label === n.group);
  if (!group) return null;
  if (!n.attribute) return { what: "group", group };
  const attribute = group.attributes.find((a) => a.label === n.attribute);
  return attribute ? { what: "attribute", group, attribute } : null;
}

/** Everything that is done to a group or an attribute without a form. */
function useChanges(versionOf: VersionOf) {
  const orderGroups = useOrderGroups();
  const orderAttributes = useOrderAttributes();
  const saveAttribute = useSaveAttribute();
  const deleteGroup = useDeleteGroup();
  const order = async ({ key, label }: { key: string; label: string }, before: string[], to: number, send: (keys: string[]) => Promise<unknown>) => {
    const failed = (err: unknown) => toast({ text: `${label} was not moved. ${saySaveFailed(err)}` });
    const after = moved(before, key, to);
    try {
      await send(after);
      toast({ text: `${label} is number ${after.indexOf(key) + 1} of ${after.length}`, undo: () => void send(before).catch(failed) });
    } catch (err) {
      failed(err);
    }
  };
  /** Reads the group again first, so that only this one value changes. */
  const retire = async (g: CatalogGroup, a: AttributeDefinition, retired: boolean) => {
    const now = await readSection<Listed, object>("attributes");
    const fresh = now.settings.groups.find((x) => x.key === g.key)?.attributes.find((x) => x.key === a.key);
    if (!fresh) throw new Error(`${a.label} was deleted meanwhile.`);
    await saveAttribute.mutateAsync({ group: g.key, key: a.key, version: now.versions?.[g.key]?.version, input: inputOf(draftOf(g, { ...fresh, retired })) });
  };
  const reuse = async (g: CatalogGroup, a: AttributeDefinition) => {
    try {
      await retire(g, a, false);
      toast({ text: `${a.label} can be filled in again`, undo: () => void retire(g, a, true).catch((err) => toast({ text: `It was not retired. ${saySaveFailed(err)}` })) });
    } catch (err) {
      toast({ text: `${a.label} was not changed. ${saySaveFailed(err)}` });
    }
  };
  const stopUse = async (g: CatalogGroup, a: AttributeDefinition) => {
    await retire(g, a, true);
    toast({ text: `${a.label} is retired`, undo: () => void reuse(g, a) });
  };
  const remove = async (g: CatalogGroup) => {
    await deleteGroup.mutateAsync({ key: g.key, version: versionOf(g.key) });
    toast({ text: `${g.label} is deleted` });
  };
  return { orderGroups, orderAttributes, order, reuse, stopUse, remove };
}

interface CatalogProps {
  groups: CatalogGroup[];
  still: boolean;
  versionOf: VersionOf;
}

function Catalog({ groups, still, versionOf }: CatalogProps) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const changes = useChanges(versionOf);
  const own = ownOf(groups);
  const [open, setOpen] = useState<string[]>(() => (countOf(own) < FEW && own[0] ? [own[0].key] : []));
  const [text, setText] = useState("");
  const [sheet, setSheet] = useState<Open>(null);
  const [asked, setAsked] = useState<Asked>(null);
  const searching = text.trim() !== "";
  const keys = own.map((g) => g.key);
  const moveGroup = (key: string, to: number) => void changes.order(own.find((g) => g.key === key)!, keys, to, (k) => changes.orderGroups.mutateAsync(k));
  const actsOf = (g: CatalogGroup): GroupActs => {
    const inside = g.attributes.map((a) => a.key);
    return {
      add: () => setSheet({ what: "attribute", group: g }),
      edit: () => setSheet({ what: "group", group: g }),
      remove: () => setAsked({ what: "delete", group: g }),
      moveAttribute: (key, to) => void changes.order(g.attributes.find((a) => a.key === key)!, inside, to, (k) => changes.orderAttributes.mutateAsync({ group: g.key, keys: k })),
      editAttribute: (attribute) => setSheet({ what: "attribute", group: g, attribute }),
      retire: (attribute) => setAsked({ what: "retire", group: g, attribute }),
      useAgain: (a) => void changes.reuse(g, a),
    };
  };
  const close = (key?: string) => {
    focus(key ? `group:${key}` : "add");
    setSheet(null);
  };
  const saved = (key: string) => {
    setText("");
    setOpen((now) => [...now, key]);
    close(key);
  };
  const add = still ? null : <Button type="button" data-focus="add" onClick={() => setSheet({ what: "group" })}><Plus aria-hidden />Add a group</Button>;
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <Head own={own} add={own.length > 0 && add} fold={groups.length > 0 && !searching && <Fold all={groups.map((g) => g.key)} open={open} setOpen={setOpen} />} />
      {countOf(own) >= SEARCHED_FROM && <SearchInput type="search" className="max-w-100" aria-label="Search the attributes and options" placeholder="Search the attributes and options" value={text} onChange={(e) => setText(e.target.value)} />}
      {own.length === 0 && <Say icon={Tag} title="Add details to your work" actions={add}>A group holds details such as a billing code, a contact or a review date. People fill them in on projects and other work, and find the work by them.</Say>}
      <NothingFound groups={groups} text={text} onClear={() => setText("")} />
      <SortableList keys={keys} onMove={moveGroup}>
        {groups.map((g) => {
          const attributes = found(g, text);
          return attributes && (
            <GroupCard
              key={g.key}
              group={g}
              attributes={attributes}
              open={searching || open.includes(g.key)}
              onOpen={() => setOpen(toggled(open, g.key))}
              acts={still || g.builtin ? undefined : actsOf(g)}
              place={searching ? undefined : { at: keys.indexOf(g.key), count: keys.length, move: (to) => moveGroup(g.key, to) }}
            />
          );
        })}
      </SortableList>
      <Editing sheet={sheet} versionOf={versionOf} onClose={close} onSaved={saved} onOpen={(n) => setSheet(named(groups, n))} />
      <Question asked={asked} onClose={() => { focus(asked ? `group:${asked.group.key}` : "add", "add"); setAsked(null); }} changes={changes} />
    </div>
  );
}

const toggled = (open: string[], key: string) => (open.includes(key) ? open.filter((k) => k !== key) : [...open, key]);

function Head({ own, add, fold }: { own: CatalogGroup[]; add: ReactNode; fold: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-base font-semibold">{own.length ? `${plural(own.length, "group")} with ${plural(countOf(own), "attribute")}` : "No groups of your own"}</h2>
      <div className="flex gap-1.5">{fold}{add}</div>
    </div>
  );
}

function Fold({ all, open, setOpen }: { all: string[]; open: string[]; setOpen: (open: string[]) => void }) {
  const isOpen = all.every((k) => open.includes(k));
  return <Button type="button" variant="link" onClick={() => setOpen(isOpen ? [] : all)}>{isOpen ? "Close all" : "Open all"}</Button>;
}

function NothingFound({ groups, text, onClear }: { groups: CatalogGroup[]; text: string; onClear: () => void }) {
  if (!text.trim() || groups.some((g) => found(g, text))) return null;
  return <p role="status">Nothing matches “{text.trim().slice(0, 60)}”. <Button type="button" variant="link" className="px-1" onClick={onClear}>Show all</Button></p>;
}

interface EditingProps {
  sheet: Open;
  versionOf: VersionOf;
  onClose: (key?: string) => void;
  onSaved: (key: string) => void;
  onOpen: (name: AlikeName) => void;
}

function Editing({ sheet, versionOf, onClose, onSaved, onOpen }: EditingProps) {
  if (!sheet) return null;
  const { group } = sheet;
  if (sheet.what === "group") return <GroupSheet key={group?.key} group={group} version={group && versionOf(group.key)} onClose={() => onClose(group?.key)} onSaved={onSaved} onOpen={onOpen} />;
  return <AttributeSheet key={sheet.attribute?.key} group={sheet.group} attribute={sheet.attribute} version={versionOf(sheet.group.key)} onClose={() => onClose(sheet.group.key)} onSaved={() => onSaved(sheet.group.key)} onOpen={onOpen} />;
}

function Question({ asked, onClose, changes }: { asked: Asked; onClose: () => void; changes: ReturnType<typeof useChanges> }) {
  const last = useRef(asked);
  if (asked) last.current = asked;
  const q = last.current;
  if (!q) return null;
  const same = { open: asked !== null, onOpenChange: (open: boolean) => { if (!open) onClose(); } };
  if (q.what === "delete") {
    const { can, title, text } = sayDelete(q.group);
    if (!can) return <ConfirmDialog {...same} title={title} description={text} confirmLabel="Close" onConfirm={() => Promise.resolve(onClose())} />;
    return <ConfirmDialog {...same} title={title} description={text} confirmLabel="Delete the group" cancelLabel="Keep it" destructive onConfirm={() => changes.remove(q.group).then(onClose)} />;
  }
  const { group, attribute: a } = q;
  const keeps = a.uses ? `${held(a.uses, group.kinds)} ${a.uses === 1 ? "keeps" : "keep"} what is filled in, and people still see it.` : "Nothing has it filled in.";
  return <ConfirmDialog {...same} title={`Retire ${a.label}?`} description={`${keeps} Nobody can fill it in from now on. You can use it again later.`} confirmLabel="Retire it" cancelLabel="Keep it" onConfirm={() => changes.stopUse(group, a).then(onClose)} />;
}
