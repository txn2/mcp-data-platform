import * as React from "react";
import { BookOpen, Plug } from "lucide-react";

import { readCatalog, useCopyCatalog, useEditCatalog, useMissingIn, useMoveConnections, useTakeBackCatalog, type CatalogText, type CatalogVersion, type OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { sayBulk, toastWithUndo } from "@/api/changes";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { compareNames } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { refusalOf } from "./AddCatalog";
import { NameFields, type Names } from "./names";
import { sayUsers } from "./users";
import { connectionId, inQuotes, sayNames, uses } from "./words";

const textOf = ({ name, version = "", description = "" }: OneCatalog): CatalogText => ({ name, version, description });

/** The name, the version and what it is for. */
export function EditCatalog({ catalog, onClose }: { catalog: OneCatalog; onClose: () => void }) {
  const [draft, setDraft] = React.useState(() => textOf(catalog));
  const edit = useEditCatalog();
  const first = useSavedFirst({
    start: { catalog, version: catalog.revision },
    read: async () => {
      const now = await readCatalog(catalog.id);
      return { catalog: now, version: now.revision };
    },
    differ: ({ catalog: was }, { catalog: now }) => ([["Name", "name"], ["Version", "version"], ["Description", "description"]] as const).filter(([, k]) => (was[k] ?? "") !== (now[k] ?? "")).map(([label, k]) => ({ label, theirs: now[k] || "Empty" })),
    onTheirs: ({ catalog: theirs }) => setDraft(textOf(theirs)),
  });
  const text = { name: draft.name.trim(), version: draft.version.trim(), description: draft.description.trim() };
  const dirty = JSON.stringify(text) !== JSON.stringify(textOf(first.based.catalog));
  const { refused, failure } = refusalOf(edit.error, "The changes could not be saved");
  const save = () => {
    if (!dirty) return onClose();
    return edit.mutate({ catalog: first.based.catalog, text }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && edit.reset()) });
  };
  const others = catalog.versions.length;
  return (
    <Sheet
      open
      title="Edit catalog"
      onClose={onClose}
      dirty={dirty}
      busy={edit.isPending}
      onSubmit={save}
      failure={first.note ?? failure}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={first.note ? "Choose which values to keep first." : undefined} busy={edit.isPending && "Saving…"}>Save</Button></>}
    >
      <NameFields of={catalog} value={{ ...draft, id: null }} refused={refused} onChange={({ name, version }) => { setDraft({ ...draft, name, version }); if (edit.isError) edit.reset(); }} />
      {others > 0 && text.name !== catalog.name && <p role="status" className="text-muted-foreground">{others === 1 ? "The other version keeps" : "The other versions keep"} the name {inQuotes(catalog.name)}.</p>}
      <TextAreaField label="Description" rows={5} max={2000} help="What the API is used for." value={draft.description} onChange={(description) => setDraft({ ...draft, description })} />
    </Sheet>
  );
}

/** Makes the next version from this one. */
export function CopyCatalog({ catalog, onClose, onOpen }: { catalog: OneCatalog; onClose: () => void; onOpen: (id: string) => void }) {
  const [names, setNames] = React.useState<Names>({ name: catalog.name, version: "", id: null });
  const copy = useCopyCatalog();
  const { remove, refresh } = useTakeBackCatalog();
  const { refused, failure } = refusalOf(copy.error, "The catalog could not be copied");
  const save = () => copy.mutate({ from: catalog.id, version: names.version.trim(), ...(names.id && { id: names.id.trim() }) }, {
    onSuccess: (made) => {
      onOpen(made.id);
      toastWithUndo(`You are now in version ${made.version}. You can change its API descriptions.`, () => remove(made.id).then(() => onOpen(catalog.id)), refresh);
    },
  });
  const n = catalog.descriptions;
  const waits = catalog.api_descriptions.some((d) => d.waiting);
  return (
    <Sheet
      open
      kind="small"
      title="Copy to a new version"
      onClose={onClose}
      dirty={names.version !== ""}
      busy={copy.isPending}
      onSubmit={save}
      failure={failure}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={copy.isPending && "Copying…"}>Copy</Button></>}
    >
      <NameFields copyOf={catalog} value={names} refused={refused} onChange={(next) => { setNames(next); if (copy.isError) copy.reset(); }} />
      <p className="text-muted-foreground wrap-anywhere">
        {n > 0 ? `${plural(n, "API description")} ${n === 1 ? "is" : "are"} copied.` : "The new version has no API description yet."} {waits ? "The change waiting for review, the" : "The"} knowledge and the schedule of the checks are not copied. Connections keep using {catalog.version ? `version ${catalog.version}` : "this catalog"}.
      </p>
    </Sheet>
  );
}

const versionItem = (v: CatalogVersion): PickItem => ({
  id: v.id,
  icon: BookOpen,
  name: v.version ? `Version ${v.version}` : "No version",
  detail: `${plural(v.operations, "operation")}, ${v.connections ? `used by ${plural(v.connections, "connection")}` : "not used yet"}`,
});
const newest = (versions: CatalogVersion[]) => [...versions].sort((a, b) => compareNames(b.version ?? "", a.version ?? ""))[0]?.id ?? null;

/** Lets connections use another version of the API. */
export function MoveConnections({ catalog, onClose }: { catalog: OneCatalog; onClose: () => void }) {
  const [to, setTo] = React.useState(() => newest(catalog.versions));
  const movable = catalog.connections.filter((c) => !c.file).map(connectionId);
  const [chosen, setChosen] = React.useState(movable);
  const target = catalog.versions.find((v) => v.id === to);
  const move = useMoveConnections((moved) => {
    const { applied } = moved;
    const names = applied.map((id) => id.slice(id.indexOf("/") + 1));
    const done = applied.length ? `${sayNames(names.map(inQuotes))} ${uses(applied.length)} version ${target?.version ?? ""} now` : "";
    return moved.skipped.length ? `${done}${done && ". "}${sayBulk(moved, ["connection", "connections"], "moved")}` : done;
  });
  return (
    <Sheet
      open
      title="Move connections to another version"
      onClose={onClose}
      dirty={false}
      busy={move.isPending}
      onSubmit={() => to && move.mutate({ from: catalog.id, to, connections: chosen }, { onSuccess: onClose })}
      failure={move.error && `No connections were moved: ${move.error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={move.isPending && "Moving…"}>{chosen.length ? `Move ${plural(chosen.length, "connection")}` : "Move"}</Button></>}
    >
      <PickOneField label="Move to" required missing="Choose a version." source={{ word: ["version", "versions"], placeholder: "Search versions", items: catalog.versions.map(versionItem) }} value={to} onChange={setTo} />
      <Missing catalog={catalog} to={to} />
      <PickManyField
        label="Connections"
        required
        missing="Choose at least one connection."
        source={{ word: ["connection", "connections"], placeholder: "Search connections", items: catalog.connections.map((c) => ({ id: connectionId(c), name: c.name, icon: Plug, reason: c.file ? "Set in the configuration file of the server." : undefined })) }}
        value={chosen}
        onChange={setChosen}
      />
      <p className="text-muted-foreground">They use the other version immediately.</p>
    </Sheet>
  );
}

/** What the other version does not have, and what in the portal needs it. */
function Missing({ catalog, to }: { catalog: OneCatalog; to: string | null }) {
  const { data, isError, refetch } = useMissingIn(catalog.id, to);
  if (isError) return <Note tone="warn" title="The two versions could not be compared.">The other version may not have all operations. <Button type="button" variant="link" size="text" onClick={() => void refetch()}>Try again</Button></Note>;
  if (!data) return to && <p role="status" className="text-muted-foreground">Comparing the two versions…</p>;
  if (data.total === 0) return <p role="status" className="text-muted-foreground">The other version has all operations of this version.</p>;
  const one = data.total === 1;
  const users = data.used_by.length;
  return (
    <div role="status">
      <Note tone="warn" title={`${plural(data.total, "operation")} of ${catalog.version ? `version ${catalog.version}` : "this catalog"} ${one ? "is" : "are"} missing in the other version.`}>
        {users === 0 ? `${one ? "It is" : "They are"} not used in this portal.` : `${sayUsers(data.used_by, true)} ${uses(users)} ${one ? "it" : "some of them"} and will fail.`}
      </Note>
    </div>
  );
}
