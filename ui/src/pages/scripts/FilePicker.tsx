import { useState } from "react";
import { useAssets, useSearchAssets } from "@/api/portal/hooks/assets";
import type { StoredFileKind } from "@/api/portal/hooks/fileVersions";
import { useResources } from "@/api/resources/hooks";
import { Input } from "@/components/ui/input";
import { parseRef } from "@/lib/entityRefs";
import { refOf } from "@/lib/refScheme";
import { useDebounced } from "@/lib/useDebounced";
import { useAuthStore } from "@/stores/auth";

// FilePicker finds the resource or asset an automation runs for (#2439), by
// name among the files the reader may choose: their own, or for an
// administrator any they find. A reference or an address pasted in is taken as
// it is.

/** PickedFile is the file chosen: its reference, and its name when it was found by one. */
export interface PickedFile {
  reference: string;
  name: string;
}

interface Candidate extends PickedFile {
  owner: string;
}

// PAGE is how many files a search reads at once, the server's own list cap.
const PAGE = 100;
/** SHOWN is how many of them the list under the field offers. */
const SHOWN = 8;

/** isReference reports whether typed text names a file outright. */
function isReference(text: string): boolean {
  return parseRef(text) !== null || /^[a-z][a-z0-9+.-]*:\/\/\S+$/i.test(text);
}

function useCandidates(kind: StoredFileKind, query: string): Candidate[] {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const resources = useResources({ q: query || undefined, limit: PAGE });
  const listed = useAssets({ limit: PAGE });
  const searched = useSearchAssets(query, { limit: PAGE });
  const found: Candidate[] =
    kind === "resource"
      ? (resources.data?.resources ?? []).map((r) => ({
          reference: refOf("resource", r.id),
          name: r.original_filename || r.filename,
          owner: r.uploader_email,
        }))
      : (query ? (searched.data?.data ?? []).map((s) => s.asset) : (listed.data?.data ?? [])).map((a) => ({
          reference: refOf("asset", a.id),
          name: a.name,
          owner: a.owner_email,
        }));
  return found.filter((c) => isAdmin || c.owner.toLowerCase() === me).slice(0, SHOWN);
}

export function FilePicker({
  id,
  kind,
  onPick,
}: {
  id: string;
  kind: StoredFileKind;
  /** onPick is told the file chosen, or null while the text names none. */
  onPick: (file: PickedFile | null) => void;
}) {
  const [text, setText] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const candidates = useCandidates(kind, useDebounced(text.trim(), 200));
  const list = `${id}-files`;
  const type = (value: string) => {
    setText(value);
    setOpen(true);
    setActive(-1);
    const typed = value.trim();
    onPick(isReference(typed) ? { reference: typed, name: typed } : null);
  };
  const pick = (c: Candidate) => {
    setText(c.name);
    setOpen(false);
    setActive(-1);
    onPick({ reference: c.reference, name: c.name });
  };
  const keys: Record<string, () => void> = {
    ArrowDown: () => setActive((i) => Math.min(i + 1, candidates.length - 1)),
    ArrowUp: () => setActive((i) => Math.max(i - 1, 0)),
    Enter: () => candidates[active] && pick(candidates[active]),
    Escape: () => setOpen(false),
  };
  const showing = open && !isReference(text.trim());
  return (
    <div className="relative">
      <Input
        id={id}
        role="combobox"
        autoComplete="off"
        aria-expanded={showing}
        aria-controls={list}
        aria-activedescendant={active >= 0 ? `${list}-${active}` : undefined}
        placeholder={kind === "resource" ? "Find a resource" : "Find an asset"}
        value={text}
        onChange={(e) => type(e.target.value)}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(e) => {
          const act = showing ? keys[e.key] : undefined;
          if (!act) return;
          e.preventDefault();
          act();
        }}
      />
      {showing && (
        <ul
          id={list}
          role="listbox"
          aria-label="Files"
          className="absolute z-50 mt-1 max-h-56 w-full overflow-auto rounded-md border bg-popover text-popover-foreground shadow-md"
        >
          {candidates.length === 0 && <li className="px-3 py-1.5 text-sm text-muted-foreground">No file you can choose matches.</li>}
          {candidates.map((c, i) => (
            <li
              key={c.reference}
              id={`${list}-${i}`}
              role="option"
              aria-selected={i === active}
              className={`flex cursor-pointer items-center justify-between gap-2 px-3 py-1.5 text-sm ${i === active ? "bg-accent" : "hover:bg-accent"}`}
              // The field's blur closes the list, so the choice is made before it.
              onMouseDown={(e) => {
                e.preventDefault();
                pick(c);
              }}
            >
              <span className="min-w-0 truncate">{c.name}</span>
              <span className="min-w-0 shrink-[2] truncate text-xs text-muted-foreground">{c.owner}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
