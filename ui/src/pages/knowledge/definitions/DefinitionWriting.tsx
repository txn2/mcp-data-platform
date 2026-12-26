import { useRef, useState } from "react";

import type { DefinitionKind } from "@/api/portal/catalog";
import { createDefinition, deleteDefinition, editDefinition, readDefinition, useNameAnswer, useOneDefinition, type DefinitionEdit, type Like, type OneDefinition } from "@/api/portal/hooks/definitions";
import { versionOf } from "@/api/portal/hooks/catalogTables";
import { PickOneField } from "@/components/ui/picker";
import { TextField } from "@/components/ui/text-field";
import { Loading, Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { PickItem } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { chosenItem, groupsWithout } from "../parts/definitionSource";
import { PART_OF, partLabel, partPath, thingPath } from "../parts/catalogPlaces";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { ThingPage, upTo } from "../parts/ThingPage";
import { Writing, type Based } from "../parts/Writing";
import { useDefinitionWriting } from "./useDefinitionWriting";
import { CREATED, isGlossary, MEANING_MAX, nameMax, quoted, REFUSED, SAVED, sayUnseen, TAKEN, WHO_READS, WORDS } from "./words";

export interface Definition {
  name: string;
  text: string;
  parent: string;
}

const PAUSE = 300;
const labelOf = (kind: DefinitionKind) => (kind === "glossary_node" ? "What belongs in it" : "What it means");

function Beside({ like }: { like: Like }) {
  const href = inBase(thingPath(like.reference));
  return <ItemLink name={quoted(like.name)} href={href} onOpen={() => window.open(href, "_blank", "noopener")} />;
}

/** The ones with this name, each opened in a tab beside what is being written. */
function Already({ found }: { found: Like[] }) {
  if (found.length === 0) return null;
  return (
    <p className="text-muted-foreground">
      There is already{" "}
      {found.map((like, i) => (
        <span key={like.reference}>{i > 0 && " and "}<Beside like={like} />{like.parent_name && <> in <bdi>{like.parent_name}</bdi></>}</span>
      ))}.
    </p>
  );
}

interface FieldsProps {
  kind: DefinitionKind;
  value: Definition;
  /** The name it has now, which is free for it. */
  except?: OneDefinition;
  change: (part: Partial<Definition>) => void;
}

/** Whether the name is free there, or nothing while it is typed or is the one it has. */
function useNameNow({ kind, value: { name, parent }, except }: Omit<FieldsProps, "change">) {
  const typed = name.trim();
  const asked = useDebounced(typed, PAUSE);
  const mine = typed === except?.name && parent === (except.parent ?? "");
  const { data } = useNameAnswer({ kind, name: mine ? "" : asked, parent, except: except?.reference });
  return mine || typed !== asked ? undefined : data;
}

function NameField({ change, ...props }: FieldsProps) {
  const { kind, value } = props;
  const answer = useNameNow(props);
  const taken = answer && !answer.available ? (answer.reason ?? TAKEN) : "";
  const { one, example } = WORDS[kind];
  return (
    <div className="grid gap-1">
      <TextField label="Name" required missing={`Give the ${one} a name.`} max={nameMax(kind)} example={example} value={value.name} onChange={(v) => change({ name: v })} check={() => taken} />
      <div role="status"><Already found={answer?.same_name ?? []} /></div>
    </div>
  );
}

function GroupField({ value, reference, known, change }: { value: string; reference?: string; known?: PickItem; change: (parent: string) => void }) {
  // The name of the one it is in may be read after the form is open.
  const [chosen, setChosen] = useState<PickItem>();
  const group = [chosen, known].find((g) => g?.id === value);
  return <PickOneField label="Group" help="Optional." source={groupsWithout(reference)} value={value || null} known={group && [group]} onChange={(id, item) => { setChosen(item ?? undefined); change(id ?? ""); }} />;
}

const basedIn = (d: OneDefinition): Based<Definition> => ({
  value: { name: d.name, text: d.aspects.description ?? "", parent: d.parent ?? "" },
  versions: { name: versionOf(d.versions, "name"), description: versionOf(d.versions, "description"), parent: versionOf(d.versions, "parent") },
});

/** Only what is different, so that nothing else is written. */
function changesOf(value: Definition, was: Definition): Pick<DefinitionEdit, "name" | "description" | "parent"> {
  return {
    ...(value.name.trim() !== was.name && { name: value.name.trim() }),
    ...(value.text.trim() !== was.text.trim() && { description: value.text.trim() }),
    ...(value.parent !== was.parent && { parent: value.parent }),
  };
}

const readOf = ({ name, text }: Definition) => `${name}\n\n${text}`;
const shared = { who: WHO_READS, max: MEANING_MAX, refused: REFUSED, read: readOf };

/** Changes the name, the meaning and the group of one. */
export function EditDefinition({ definition, parentName, onDone, onRenamed }: { definition: OneDefinition; parentName?: string; onDone: () => void; /** A tag's address goes with its name. */ onRenamed: (reference: string) => void }) {
  const { said } = useDefinitionWriting();
  const { kind, reference, renamed_unseen: unseen = 0 } = definition;
  const send = async (value: Definition, { value: was, versions }: Based<Definition>) => {
    const changes = changesOf(value, was);
    const sent = Object.fromEntries(Object.keys(changes).map((part) => [part, versions[part]!]));
    const now = await editDefinition({ reference, ...changes, versions: sent });
    const back = changesOf(was, value);
    said(SAVED, () => editDefinition({ reference: now.reference, ...back }));
    if (now.reference !== reference) onRenamed(now.reference);
  };
  return (
    <Writing<Definition>
      {...shared}
      title={<>Edit {quoted(definition.name)}</>}
      label={labelOf(kind)}
      word={WORDS[kind].one}
      draftKey={`definition:${reference}`}
      start={basedIn(definition)}
      onRead={async () => basedIn(await readDefinition(reference))}
      onSend={send}
      onDone={onDone}
      before={(value, change) => (
        <>
          <NameField kind={kind} value={value} except={definition} change={change} />
          {unseen > 0 && value.name.trim() !== definition.name && <Note tone="warn">{sayUnseen(unseen)}</Note>}
        </>
      )}
      after={(value, change) => isGlossary(kind) && <GroupField value={value.parent} reference={reference} known={definition.parent ? chosenItem("glossary_node", definition.parent, parentName ?? "") : undefined} change={(parent) => change({ parent })} />}
    />
  );
}

interface NewTextProps {
  kind: DefinitionKind;
  group?: OneDefinition;
  onSend: (value: Definition) => Promise<void>;
  onDone: () => void;
}

function NewText({ kind, group, onSend, onDone }: NewTextProps) {
  const { one } = WORDS[kind];
  const start = { value: { name: "", text: "", parent: group?.reference ?? "" }, versions: {} };
  return (
    <Writing<Definition>
      {...shared}
      title={<span className="sr-only">Write the new {one}</span>}
      label={labelOf(kind)}
      word={one}
      draftKey={`new-${kind}`}
      start={start}
      fresh
      save={`Create the ${one}`}
      onSend={onSend}
      onDone={onDone}
      before={(value, change) => (
        <>
          {group && <p className="text-muted-foreground">It goes into the group {quoted(group.name)}. You can change that at the end.</p>}
          <NameField kind={kind} value={value} change={change} />
        </>
      )}
      after={(value, change) => isGlossary(kind) && <GroupField value={value.parent} known={group && chosenItem("glossary_node", group.reference, group.name)} change={(parent) => change({ parent })} />}
    />
  );
}

/** In the group it starts in, whose name is read first. A group that is gone leaves it in none. */
function InGroup({ reference, ...props }: NewTextProps & { reference: string }) {
  const { data, isPending } = useOneDefinition(reference);
  return isPending ? <Loading label="Loading the group" /> : <NewText {...props} group={data} />;
}

/** Writes a new one. It is opened once it is there. */
export function NewDefinition({ kind, inside, onNavigate }: KnowledgePageProps & { kind: DefinitionKind; inside: string }) {
  const { said, refresh } = useDefinitionWriting();
  const list = partPath(PART_OF[kind]);
  const { one } = WORDS[kind];
  const up = inside ? thingPath(inside) : list;
  const made = useRef(up);
  const send = async ({ name, text, parent }: Definition) => {
    const { reference } = await createDefinition({ kind, name: name.trim(), description: text.trim() || undefined, parent: parent || undefined });
    made.current = thingPath(reference);
    said(CREATED(one), async () => {
      await deleteDefinition(reference);
      onNavigate(up);
      await refresh();
    });
  };
  const written = { kind, onSend: send, onDone: () => onNavigate(made.current, { replace: true }) };
  return (
    <ThingPage
      up={upTo(onNavigate, partLabel(PART_OF[kind]), list)}
      word={one}
      name={`New ${one}`}
      onAgain={() => undefined}
      gone={{ text: "", go: "" }}
      first={inside ? <InGroup reference={inside} {...written} /> : <NewText {...written} />}
    />
  );
}
