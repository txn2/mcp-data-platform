import { useState } from "react";

import { useAutomationsChanged } from "@/api/automations/list";
import { saveNames, useRenamePreview, useWork, type RenamePreview } from "@/api/automations/one";
import { changedSince, toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { quoted, slugOf, titleOf, whyNot } from "../words";
import type { One } from "./useOne";

const NAME_MAX = 200;
const CODE_MAX = 128;
const LOADERS = 5;
const WAIT = 300;

const Lines = ({ title, lines }: { title: string; lines: string[] }) => lines.length > 0 && <div><p className="font-semibold">{title}</p><ul className="list-disc pl-5 wrap-anywhere">{lines.map((l) => <li key={l}>{l}</li>)}</ul></div>;

function Effects({ preview: p }: { preview: RenamePreview }) {
  return (
    <div className="grid gap-2 rounded-md border px-3 py-2">
      <Lines title="What does not change" lines={p.stays} />
      <Lines title="What changes" lines={p.changes} />
      <Lines title="Where the old name is still used" lines={p.unchanged} />
    </div>
  );
}

const loaded = (l: { name?: string; display_name?: string }) => l.display_name || l.name || "An automation you cannot open";

/** Who loads a library by its name, which therefore has to stay. */
function Loaders({ list }: { list: RenamePreview["loaders"] }) {
  if (list.length === 0) return null;
  return (
    <Note title={`${plural(list.length, "automation")} ${list.length === 1 ? "loads" : "load"} this library by its name in code`}>
      <ul className="list-disc pl-5 wrap-anywhere">{list.slice(0, LOADERS).map((l, i) => <li key={i}>{loaded(l)}</li>)}</ul>
      {list.length > LOADERS && <p>and {list.length - LOADERS} more</p>}
      <p>The name in code can be changed when none of them loads it.</p>
    </Note>
  );
}

function useNames({ one: { id, row }, onClose }: { one: One; onClose: () => void }) {
  const [name, setName] = useState(titleOf(row));
  const [code, setCode] = useState(row.name);
  const [based] = useState(row.version);
  const to = slugOf(code);
  const asked = useDebounced(to, WAIT);
  const other = to !== "" && to !== row.name;
  const preview = useRenamePreview(id, asked, other && asked === to);
  const work = useWork();
  // Somebody saved first and the person was told: the next save goes over it.
  const since = changedSince(work.error);
  const after = useAutomationsChanged();
  const sent = { display_name: name.trim(), name: to };
  const was = { display_name: titleOf(row), name: row.name };
  const known = other ? preview.data : undefined;
  const wrong = known?.problem ?? (other && preview.isError ? whyNot(preview.error) : "");
  const send = () => {
    if (sent.display_name === was.display_name && sent.name === was.name) return onClose();
    work.mutate(async () => {
      const { version } = await saveNames(id, since ? row.version : based, sent);
      onClose();
      toastWithUndo(sent.display_name === was.display_name ? `The name in code is now ${quoted(sent.name, 50)}` : `It is now called ${quoted(sent.display_name, 50)}`, () => saveNames(id, version, was), after);
    });
  };
  return { name, setName, code, setCode, to, known, wrong, work, send, since };
}

/** What the new name in code does, or why it cannot be taken. */
function CodeName({ of: { code, setCode, to, known, wrong } }: { of: ReturnType<typeof useNames> }) {
  return (
    <>
      <TextField
        label="Name in code and links"
        required
        code
        missing="Enter a name."
        max={CODE_MAX}
        help="Assistants and other automations use this name. Small letters, numbers and -."
        value={code}
        onChange={setCode}
        check={(v) => (slugOf(v) ? wrong : "Use at least one letter or number.")}
      />
      {to !== "" && to !== code && !wrong && <p className="text-xs text-muted-foreground wrap-anywhere">It becomes <code className="font-mono text-code">{to}</code>.</p>}
      {known && <Loaders list={known.loaders} />}
      {known && !wrong && <Effects preview={known} />}
    </>
  );
}

/** Its name for people, and its name in code and links. */
export function RenameSheet({ one, onClose }: { one: One; onClose: () => void }) {
  const n = useNames({ one, onClose });
  const { row } = one;
  const busy = n.work.isPending;
  return (
    <Sheet
      open
      kind="small"
      title="Rename"
      about={titleOf(row)}
      dirty={n.name !== titleOf(row) || n.code !== row.name}
      busy={busy}
      onClose={onClose}
      onSubmit={n.send}
      failure={n.work.isError && <Note tone="error" title="It was not renamed">{n.since ? "Someone saved this automation since you opened this window. Press Rename again to keep your names." : whyNot(n.work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Renaming…"}>Rename</Button></>}
    >
      <TextField label="Name" required missing="Enter a name." max={NAME_MAX} help="People see this name in the portal." value={n.name} onChange={n.setName} />
      <CodeName of={n} />
    </Sheet>
  );
}
