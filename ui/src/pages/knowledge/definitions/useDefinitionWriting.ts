import { changedSince, toastWithUndo, undoChange } from "@/api/changes";
import { putBack, useCatalogRefresh } from "@/api/portal/hooks/catalogTables";
import { changeUses, deleteDefinition, editDefinition, mergeTags, type DefinitionChange, type OneDefinition, type UsePlace, type UsesChanged } from "@/api/portal/hooks/definitions";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { sayRefused } from "../parts/useCatalogWriting";
import { quoted, WORDS } from "./words";

const NOTHING = "The change could not be saved";
const refsOf = (places: { reference: string }[]) => places.map((p) => p.reference);

/** Tables that came from another domain go back there. All others are only taken off. */
async function sendHome(reference: string, places: { reference: string; from?: string }[], again: string[]) {
  const homes = new Map<string, string[]>();
  for (const { reference: table, from } of places) if (from) homes.set(from, [...(homes.get(from) ?? []), table]);
  const loose = places.filter((p) => !p.from).map((p) => p.reference);
  if (loose.length || again.length) await changeUses(reference, again, loose);
  // One after the other: each reads the domains that the one before has left.
  for (const [home, tables] of homes) await changeUses(home, tables, []);
}

/** Takes back what a change of the uses did, and only that. */
export const takeBack = (reference: string, { added, removed }: UsesChanged) => {
  const from = new Map((added?.moved ?? []).map((m) => [m.reference, m.from]));
  return sendHome(reference, (added?.changed ?? []).map((r) => ({ reference: r, from: from.get(r) })), removed?.changed ?? []);
};

const saySkipped = ({ skipped }: UsesChanged) => (skipped.length ? `. ${plural(skipped.length, "place")} skipped: ${skipped[0]!.reason}` : "");

/** The changes of terms, groups, tags, domains and data products, each said in one line with its way back. */
export function useDefinitionWriting() {
  const refresh = useCatalogRefresh();
  const said = (text: string, back?: () => Promise<unknown>) => {
    void refresh();
    toastWithUndo(text, back, () => void refresh());
  };
  const refused = (what: string) => (e: unknown) => toast({ text: changedSince(e) ? `${what}: someone else just changed it. Review the latest version and try again.` : sayRefused(e, what) });

  return {
    refresh,
    said,
    /** Puts it on tables and columns. Throws when it did not work. */
    put: async (definition: Pick<OneDefinition, "reference" | "kind">, references: string[]) => {
      const answer = await changeUses(definition.reference, references, []);
      const { changed = [], moved = [] } = answer.added ?? {};
      const word = WORDS[definition.kind].tables ? "table" : "place";
      const text = `${plural(changed.length, word)} added${moved.length ? `, and ${moved.length === changed.length ? "" : `${moved.length} of them `}removed from another domain` : ""}${saySkipped(answer)}`;
      said(text, changed.length ? () => takeBack(definition.reference, answer) : undefined);
    },
    takeOff: (definition: Pick<OneDefinition, "reference" | "kind">, place: UsePlace) =>
      changeUses(definition.reference, [], [place.reference]).then(
        (answer) => said(WORDS[definition.kind].tables ? `${place.name} removed. The table is not deleted` : `Removed from ${place.name}${place.column ? `, ${place.column}` : ""}`, () => takeBack(definition.reference, answer)),
        refused(NOTHING),
      ),
    /** Into another group, or into none. Throws when it did not work. */
    move: async (definition: { reference: string; parent?: string }, to: { id: string; name: string } | null) => {
      await editDefinition({ reference: definition.reference, parent: to?.id ?? "" });
      said(to ? `Moved to ${quoted(to.name)}` : "Removed from its group", () => editDefinition({ reference: definition.reference, parent: definition.parent ?? "" }));
    },
    /** Makes two tags one. Throws when it did not work. */
    join: async (from: { reference: string; name: string }, into: { id: string; name: string }) => {
      const { change_id } = await mergeTags(from.reference, into.id);
      said(`${quoted(from.name)} was merged into ${quoted(into.name)}`, () => putBack(into.id, change_id, true));
    },
    /** Throws when it did not work. */
    remove: async ({ reference, name }: { reference: string; name: string }) => {
      const { undo } = await deleteDefinition(reference);
      said(`${quoted(name)} deleted`, undo && (() => undoChange(undo)));
    },
    /** Takes back one entry of the history. What it was just before can be put back again. */
    restore: async (now: OneDefinition, change: DefinitionChange) => {
      const { reference } = now;
      try {
        if (change.what === "uses") {
          const added = change.added ?? [];
          const removed = change.removed ?? [];
          await sendHome(reference, added, refsOf(removed));
          said("Change undone", () => changeUses(reference, refsOf(added), refsOf(removed)));
          return;
        }
        await putBack(reference, change.id!, change.what === "merged");
        if (change.what === "merged") return said(`${quoted(change.merged!.name)} is a separate tag again`);
        const was = { name: now.name, description: now.aspects.description ?? "", parent: now.parent ?? "" };
        said("Previous version restored", () => editDefinition({ reference, [change.what]: was[change.what as keyof typeof was] }));
      } catch (e) {
        refused("The change could not be undone")(e);
      }
    },
  };
}

export type DefinitionWriting = ReturnType<typeof useDefinitionWriting>;
