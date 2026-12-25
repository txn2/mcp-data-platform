import { Fragment, type ReactNode } from "react";
import { Pencil } from "lucide-react";

import type { DefinitionKind } from "@/api/portal/catalog";
import { useDefinitionUses, useOneDefinition, type OneDefinition } from "@/api/portal/hooks/definitions";
import type { PartVersion } from "@/api/portal/hooks/catalogTables";
import { useName } from "@/api/portal/hooks/names";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { EMPTY_LIST, fromAddress } from "@/lib/list";
import type { PickItem } from "@/lib/picker";
import { plural } from "@/lib/values";
import { chosenItem } from "../parts/definitionSource";
import { PART_OF, partLabel, partPath, thingPath } from "../parts/catalogPlaces";
import type { KnowledgePageProps, Navigate } from "../parts/KnowledgeFrame";
import { listOf } from "../parts/listOf";
import { Long } from "../parts/Long";
import { MentionedIn } from "../parts/MentionedIn";
import { RefLink } from "../parts/RefLink";
import { loadOf, Part, ThingPage, upTo, type Up } from "../parts/ThingPage";
import type { Known } from "./DefinitionForms";
import { DefinitionHistory } from "./DefinitionHistory";
import { EditDefinition } from "./DefinitionWriting";
import { GroupCard } from "./GroupCard";
import { UsesCard } from "./UsesCard";
import { useDefinitionActions, useDefinitionMenu, type DefinitionActions } from "./useDefinitionActions";
import { isGlossary, quoted, WORDS } from "./words";

const GONE = "It was deleted, or the address is not complete.";
const EDIT = "edit";
const FIRST = 10;

const searchOf = (path: string) => new URLSearchParams(/\?[^#]*/.exec(path)?.[0]);

/** Whoever wrote its name, meaning or group last. */
function newest(versions: OneDefinition["versions"]): PartVersion | undefined {
  return Object.values(versions ?? {}).reduce<PartVersion | undefined>((last, v) => (last && last.changed_at > v.changed_at ? last : v), undefined);
}

function ChangedBy({ versions }: Pick<OneDefinition, "versions">) {
  const last = newest(versions);
  const name = useName(last?.changed_by) ?? last?.changed_by;
  if (!last) return null;
  return <span>{name ? <><bdi>{name}</bdi> changed it</> : "Changed"} <When at={last.changed_at} /></span>;
}

/** "Term in Finance", with the group a link. */
function Kind({ definition, group, onNavigate }: { definition: OneDefinition; group?: OneDefinition; onNavigate: Navigate }) {
  const { kind, parent } = definition;
  const { One } = WORDS[kind];
  if (parent) return <span>{One} in {group ? <RefLink reference={group.reference} name={group.name} kind="" onNavigate={onNavigate} /> : "a group"}</span>;
  if (kind === "glossary_term") return <span>{One}, in no group</span>;
  return <span>{kind === "glossary_node" ? `${One}, at the top` : One}</span>;
}

/** A name that is nearly another one's, or the same one in another group. */
function Alike({ definition, onNavigate, onJoin }: { definition: OneDefinition; onNavigate: Navigate; onJoin: (into: PickItem) => void }) {
  const { kind, same_name: same = [], near = [], name, writable } = definition;
  const typo = kind === "tag" ? near.find((n) => n.uses > 0) : undefined;
  return (
    <>
      {typo && writable && (
        <Note tone="warn" title={`This is written almost like ${quoted(typo.name)}, which is used ${typo.uses === 1 ? "once" : plural(typo.uses, "time")}.`}>
          <p>It may be a typing mistake.</p>
          <Button type="button" variant="outline" className="mt-1.5" onClick={() => onJoin(chosenItem("tag", typo.reference, typo.name))}>Put them together…</Button>
        </Note>
      )}
      {same.length > 0 && (
        <Note>
          {quoted(name)} means something else in{" "}
          {same.map((twin, i) => <Fragment key={twin.reference}>{i > 0 && ", "}<RefLink reference={twin.reference} name={twin.parent_name ?? "no group"} kind="" onNavigate={onNavigate} /></Fragment>)}.
        </Note>
      )}
    </>
  );
}

function Meaning({ definition, onNavigate }: { definition: OneDefinition; onNavigate: Navigate }) {
  const text = definition.aspects.description ?? "";
  return (
    <Part title="What it means" quiet>
      {text ? <Long key={text}><MarkdownRenderer content={text} bare onNavigate={onNavigate} /></Long> : <p className="text-muted-foreground">Nobody has written yet what {definition.kind === "glossary_node" ? "belongs in it" : "it means"}.</p>}
    </Part>
  );
}

/** What the forms and the question before deleting say about it. */
function useKnown(definition: OneDefinition, parentName?: string): Known {
  const { all = 0, query, choices } = useDefinitionUses(definition.reference, EMPTY_LIST, FIRST);
  const columns = choices("kind").find((o) => o.value === "column")?.count ?? 0;
  return {
    reference: definition.reference,
    kind: definition.kind,
    name: definition.name,
    description: definition.aspects.description,
    parent: definition.parent,
    parent_name: parentName,
    children: definition.children?.length ?? 0,
    tables: all - columns,
    columns,
    hidden: query.data?.hidden ?? 0,
  };
}

function Buttons({ known, writable, onEdit, menu }: { known: Known; writable: boolean; onEdit: () => void; menu: ReturnType<ReturnType<typeof useDefinitionMenu>> }) {
  const written = Boolean(known.description);
  return (
    <>
      {writable && <Button type="button" variant={written ? "outline" : "default"} onClick={onEdit}><Pencil aria-hidden />{written ? "Edit" : "Write it"}</Button>}
      <ActionMenu label={`More for this ${WORDS[known.kind].one}`} groups={menu.actions} destructive={menu.destructive} />
    </>
  );
}

interface ShownProps extends KnowledgePageProps {
  definition: OneDefinition;
  group?: OneDefinition;
  up: Up;
}

function Body({ definition, known, actions, onNavigate }: { definition: OneDefinition; known: Known; actions: DefinitionActions; onNavigate: Navigate }): ReactNode {
  if (definition.kind === "glossary_node") return <GroupCard definition={definition} onNavigate={onNavigate} />;
  return <UsesCard definition={definition} onNavigate={onNavigate} onAdd={() => actions.ask({ what: "put", about: known })} onOff={(row) => void actions.writing.takeOff(definition, row)} />;
}

function Shown({ definition, group, up, currentPath, onNavigate }: ShownProps) {
  const { kind, reference, writable } = definition;
  const known = useKnown(definition, group?.name);
  const editing = writable && searchOf(currentPath).has(EDIT);
  const state = fromAddress(`?${searchOf(currentPath)}`);
  const here = (ref: string, edit = false) => `${thingPath(ref, state)}${edit ? `&${EDIT}=1` : ""}`;
  const open = (ref: string, edit = false) => onNavigate(here(ref, edit), { replace: true });
  const actions = useDefinitionActions({ onDeleted: up.onOpen, onJoined: (ref) => open(ref) });
  const menu = useDefinitionMenu(writable, actions, () => open(reference, true));
  const page = {
    up,
    word: WORDS[kind].one,
    name: definition.name,
    onAgain: () => undefined,
    gone: { text: GONE, go: "" },
    line: <><Kind definition={definition} group={group} onNavigate={onNavigate} /><ChangedBy versions={definition.versions} /></>,
  };
  if (editing) return <ThingPage {...page} first={<EditDefinition definition={definition} parentName={group?.name} onDone={() => open(reference)} onRenamed={(ref) => open(ref)} />} />;
  return (
    <ThingPage
      {...page}
      actions={<Buttons known={known} writable={writable} menu={menu(known, false)} onEdit={() => open(reference, true)} />}
      first={<><Alike definition={definition} onNavigate={onNavigate} onJoin={(into) => actions.ask({ what: "join", about: known, into })} /><Meaning definition={definition} onNavigate={onNavigate} /></>}
      main={<Body definition={definition} known={known} actions={actions} onNavigate={onNavigate} />}
      side={<><MentionedIn reference={reference} onNavigate={onNavigate} /><DefinitionHistory definition={definition} writing={actions.writing} />{actions.dialogs}</>}
    />
  );
}

/** One term, group, tag, domain or data product: what it means, and what has it (#3345 to #3348). */
export function DefinitionPage({ reference, kind, currentPath, onNavigate }: KnowledgePageProps & { reference: string; kind: DefinitionKind }) {
  const { data: definition, error, refetch } = useOneDefinition(reference);
  const group = useOneDefinition(definition?.parent ?? "");
  const { one, many } = WORDS[kind];
  const go = isGlossary(kind) ? "Go to the glossary" : `Go to all ${many}`;
  const up = upTo(onNavigate, partLabel(PART_OF[kind]), listOf(partPath(PART_OF[kind]), currentPath));
  if (!definition) return <ThingPage up={up} word={one} name="" load={loadOf(false, error)} onAgain={() => void refetch()} gone={{ text: GONE, go }} />;
  return <Shown key={definition.id} definition={definition} group={group.data} up={up} currentPath={currentPath} onNavigate={onNavigate} />;
}
