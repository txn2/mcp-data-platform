import { useState } from "react";
import { Tag as TagIcon } from "lucide-react";

import { findTags, useChangeTags, useTagged, useTagNamed, type Tag, type TagChange } from "@/api/admin/hooks/tags";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { quoted } from "../../parts/words";

const LONGEST = 100;
const onAssets = (n: number) => `on ${plural(n, "asset")}`;
const name = (tags: Tag[]) => (tags.length === 1 ? quoted(tags[0]!.tag) : plural(tags.length, "tag"));
/** What a set of tags is called once they were joined: "“retuns” is now part of “returns”". */
const joined = (from: Tag[], into: string) => (n: number) => `${name(from)} ${from.length === 1 ? "is" : "are"} now part of ${quoted(into)}. ${plural(n, "asset")} changed`;

interface Props {
  tags: Tag[];
  onClose: () => void;
  onDone: () => void;
}

/** One change of tags, and why it was refused. */
function useChange(onDone: () => void) {
  const change = useChangeTags();
  return {
    busy: change.isPending,
    failure: change.error?.message,
    run: (does: TagChange, said: (moved: number) => string) => change.mutate({ change: does, said }, { onSuccess: onDone }),
  };
}

/** The tag that has the wanted name already, if there is one. */
function useOther(tag: string, wanted: string): Tag | undefined {
  const settled = useDebounced(wanted, 250);
  const same = wanted.toLowerCase() === tag.toLowerCase();
  const found = useTagNamed(same || settled !== wanted ? "" : settled).data;
  return same || !found ? undefined : found;
}

const Failed = ({ title, children }: { title: string; children?: string }) => (children ? <Note tone="error" title={title}>{children}</Note> : null);

/** What a new name does, before it is given. */
function Effect({ other, after, several }: { other?: Tag; after?: number; several: boolean }) {
  if (other) return <Note title={`${quoted(other.tag)} is a tag already.`}>Both become {quoted(other.tag)}{after !== undefined && `, ${onAssets(after)}`}.</Note>;
  return several ? <p className="text-muted-foreground">It is then written in this one way on every asset.</p> : null;
}

/** A new name. Where that is a tag already, both become one, and the form says so before. */
export function RenameTag({ tags, onClose, onDone }: Props) {
  const [tag] = tags as [Tag];
  const [to, setTo] = useState(tag.tag);
  const change = useChange(onDone);
  const wanted = to.trim();
  const several = tag.spellings.length > 1;
  const other = useOther(tag.tag, wanted);
  const together = useTagged(other ? [tag.tag, other.tag] : []).data;
  const send = () => (other
    ? change.run({ does: "merge", from: [tag.tag], into: other.tag }, joined([tag], other.tag))
    : change.run({ does: "rename", from: tag.tag, to: wanted }, () => (wanted === tag.tag ? `${quoted(wanted)} is written in one way now` : `${quoted(tag.tag)} is now ${quoted(wanted)}`)));
  return (
    <Sheet
      open
      kind="small"
      title="Rename the tag"
      about={`${quoted(tag.tag)}, ${onAssets(tag.count)}`}
      dirty={wanted !== tag.tag}
      busy={change.busy}
      onClose={onClose}
      onSubmit={send}
      failure={change.failure && <Failed title="The tag was not changed.">{change.failure}</Failed>}
      footer={<><Button type="button" variant="outline" disabled={change.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={change.busy && "Renaming…"}>{other ? "Put them together" : "Rename"}</Button></>}
    >
      <TextField label="New name" required max={LONGEST} missing="Write a name." check={(v) => (v.trim() === tag.tag && !several ? "This is its name now." : "")} value={to} onChange={setTo} />
      <Effect other={other} after={together} several={several} />
    </Sheet>
  );
}

const itemOf = ({ tag, count, spellings }: Tag): PickItem => ({ id: tag.toLowerCase(), name: tag, detail: plural(count, "asset"), words: spellings.map((s) => s.tag).join(" "), icon: TagIcon });

/** The tags to choose from: first the selected ones, then the others. */
const joinSource = (tags: Tag[]): PickSource => {
  const one = tags.length === 1;
  const chosen = new Set(tags.map((t) => t.tag.toLowerCase()));
  return {
    word: ["tag", "tags"],
    placeholder: "Search tags",
    search: async (text, signal) => {
      const found = await findTags(text, signal);
      const mine = text || one ? [] : tags.map((t) => ({ ...itemOf(t), group: "Selected" }));
      const others = found.items.map(itemOf).filter((t) => text || one || !chosen.has(t.id));
      return { items: [...mine, ...others].map((t) => (one && chosen.has(t.id) ? { ...t, reason: "This is the one" } : t)), total: found.total };
    },
  };
};

function StaysField({ tags, into, onInto }: { tags: Tag[]; into: PickItem | null; onInto: (item: PickItem | null) => void }) {
  return (
    <PickOneField
      label="The tag that stays"
      required
      missing="Choose the tag that stays."
      help={tags.length === 1 ? `It replaces ${quoted(tags[0]!.tag)}.` : "It replaces the tags you selected."}
      source={joinSource(tags)}
      known={into ? [into] : []}
      value={into?.id ?? null}
      onChange={(_, item) => onInto(item)}
    />
  );
}

/** Several tags become one of them, or another one. */
export function JoinTags({ tags, stays, onClose, onDone }: Props & { /** Chosen from the start. */ stays?: string }) {
  const [into, setInto] = useState<PickItem | null>(stays ? { id: stays.toLowerCase(), name: stays, icon: TagIcon } : null);
  const change = useChange(onDone);
  const names = tags.map((t) => t.tag);
  const after = useTagged(into ? [...new Set([...names, into.name])] : []).data;
  const send = () => {
    if (!into) return;
    const from = tags.filter((t) => t.tag.toLowerCase() !== into.id);
    change.run({ does: "merge", from: from.map((t) => t.tag), into: into.name }, joined(from, into.name));
  };
  return (
    <Sheet
      open
      kind="small"
      title="Put tags together"
      about={tags.length === 1 ? `${quoted(names[0]!)}, ${onAssets(tags[0]!.count)}` : names.join(", ")}
      dirty={into !== null && into.name !== stays}
      busy={change.busy}
      onClose={onClose}
      onSubmit={send}
      failure={change.failure && <Failed title="The tags were not changed.">{change.failure}</Failed>}
      footer={<><Button type="button" variant="outline" disabled={change.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={change.busy && "Working…"}>Put them together</Button></>}
    >
      <StaysField tags={tags} into={into} onInto={setInto} />
      {into && after !== undefined && <p role="status">{quoted(into.name)} is then {onAssets(after)}.</p>}
    </Sheet>
  );
}

/** Asks before tags are taken off every asset. */
export function RemoveTags({ tags, onClose, onDone }: Props) {
  const change = useChange(onDone);
  const counted = useTagged(tags.length > 1 ? tags.map((t) => t.tag) : []).data;
  const n = tags.length === 1 ? tags[0]!.count : counted;
  const from = n === undefined ? "their assets" : plural(n, "asset");
  const one = tags.length === 1;
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={`Remove ${name(tags)} from ${from}?`}
      name={one ? tags[0]!.tag : undefined}
      description={`${one ? "The tag is" : "The tags are"} gone then. ${n === 1 ? "The asset stays as it is" : "The assets stay as they are"}.`}
      confirmLabel="Remove"
      cancelLabel={one ? "Keep the tag" : "Keep the tags"}
      loading={change.busy}
      error={change.failure}
      onConfirm={() => change.run({ does: "remove", tags: tags.map((t) => t.tag) }, (moved) => `${name(tags)} ${one ? "is" : "are"} removed from ${plural(moved, "asset")}`)}
    />
  );
}
