import { useQueryClient } from "@tanstack/react-query";
import { Folder, List, Tag } from "lucide-react";

import { useAutomationsChanged, useFiled } from "@/api/automations/list";
import { fullQuery, saveFacts, useWork, type Facts, type FullAutomation } from "@/api/automations/one";
import { toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { TextField } from "@/components/ui/text-field";
import { formatBytes } from "@/lib/format";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { Writing, type Based } from "@/pages/knowledge/parts/Writing";
import type { One } from "../page/useOne";
import { quoted } from "../words";
import { bytesOf, categoryOf, emptyHeadings, LONG_TEXT, MOST, outlineOf } from "./aboutText";

const NAME_MAX = 200;
const TAG_MAX = 100;
const TAGS_MAX = 20;

interface Written {
  name: string;
  category: string;
  tags: string[];
  text: string;
}

const basedOnFull = ({ contract: c }: FullAutomation): Based<Written> => ({
  value: { name: c.display_name || c.name, category: c.category ?? "", tags: c.tags ?? [], text: c.description },
  versions: { automation: String(c.version) },
});

const toFacts = ({ name, category, tags, text }: Written): Facts & { display_name: string } => ({ display_name: name.trim(), category, tags, description: text.trim() });
const asItem = (icon: PickItem["icon"], count?: number) => (name: string): PickItem => ({ id: name, name, icon, detail: count === undefined ? "New. Nothing has it yet" : plural(count, "automation") });

/** What is in use already, and what a person makes up. */
function useSources(): { categories: PickSource; tags: PickSource } {
  const { data } = useFiled();
  return {
    categories: {
      word: ["category", "categories"],
      placeholder: "Search categories, or type a new one",
      items: data?.categories.map((v) => asItem(Folder, v.count)(v.value)),
      create: { label: "Create the category", make: (text) => (categoryOf(text) ? asItem(Folder)(categoryOf(text)) : null) },
    },
    tags: {
      word: ["tag", "tags"],
      placeholder: "Search tags, or type a new one",
      items: data?.tags.map((v) => asItem(Tag, v.count)(v.value)),
      create: { label: "Create the tag", make: (text) => (text.trim() && text.trim().length <= TAG_MAX ? asItem(Tag)(text.trim().replace(/\s+/g, " ")) : null) },
    },
  };
}

const known = (names: string[], icon: PickItem["icon"]) => names.map((name) => ({ id: name, name, icon }));

function Before({ value, change }: { value: Written; change: (part: Partial<Written>) => void }) {
  const { categories, tags } = useSources();
  return (
    <div className="grid max-w-160 gap-3">
      <TextField label="Name" required missing="Type a name." max={NAME_MAX} value={value.name} onChange={(name) => change({ name })} />
      <PickOneField label="Category" help="The kind of work it belongs to. The list of automations can be filtered by it." source={categories} known={known(value.category ? [value.category] : [], Folder)} value={value.category || null} onChange={(id) => change({ category: id ?? "" })} />
      <PickManyField label="Tags" max={TAGS_MAX} source={tags} known={known(value.tags, Tag)} value={value.tags} onChange={(list) => change({ tags: list })} />
    </div>
  );
}

/** Headings without text, and how long it has become. */
function Under({ text }: { text: string }) {
  const [empty, size] = [emptyHeadings(text), bytesOf(text)];
  if (size > MOST) return <p role="alert" className="text-destructive">This is {formatBytes(size)}. {formatBytes(MOST)} is the most. Take some text out.</p>;
  if (empty.length > 0) return <p className="text-muted-foreground">{empty.length === 1 ? `${quoted(empty[0]!)} has` : `${empty.length} headings have`} no text yet.</p>;
  if (size >= LONG_TEXT) return <p className="text-muted-foreground">This is {formatBytes(size)}, which is long for a description. Background can go on a Knowledge page, with a link here.</p>;
  return null;
}

/** Where the name, the description, the category and the tags are written. */
export function WriteAbout({ one: { id, full, row, nameOf }, onDone }: { one: One; onDone: () => void }) {
  const qc = useQueryClient();
  const work = useWork();
  const after = useAutomationsChanged();
  const start = basedOnFull(full);
  const send = async (value: Written, based: Based<Written>) => {
    if (!value.name.trim()) throw Object.assign(new Error("It needs a name."), { status: 422 });
    if (bytesOf(value.text) > MOST) throw Object.assign(new Error("The description is too long."), { status: 422 });
    const { version } = await work.mutateAsync(() => saveFacts(id, Number(based.versions.automation), toFacts(value))) as { version: number };
    toastWithUndo("Your changes are saved", () => saveFacts(id, version, toFacts(based.value)), after);
  };
  return (
    <Writing<Written>
      title={`Edit ${quoted(start.value.name, 80)}`}
      label="Description"
      word="description"
      who="Everyone who is signed in can read it. People and assistants find the automation by these words."
      draftKey={`automation:${id}`}
      start={start}
      max={MOST}
      onSend={send}
      onRead={async () => basedOnFull(await qc.fetchQuery({ ...fullQuery(id), staleTime: 0 }))}
      onDone={onDone}
      refused={`You cannot change this automation any more. Copy your text before you leave, and ask ${row.owner ? nameOf(row.owner) : "an administrator"}.`}
      before={(value, change) => (
        <>
          <Before value={value} change={change} />
          {!value.text.trim() && (
            <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
              {row.library ? "Write it so that someone can use the functions without reading the code." : "Write it for someone who has not seen the code."}
              <Button type="button" variant="outline" onClick={() => change({ text: outlineOf(row) })}><List aria-hidden />Start with an outline</Button>
            </div>
          )}
        </>
      )}
      under={(value) => <Under text={value.text} />}
    />
  );
}
