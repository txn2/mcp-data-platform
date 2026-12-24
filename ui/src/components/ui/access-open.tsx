import { useId, useRef, useState, type ReactNode } from "react";
import { Building2, Globe, Lock } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toast } from "@/lib/toast";
import { AccessLine } from "./access-row";
import { Button } from "./button";
import { RadioField } from "./choice-field";
import { Form } from "./form";
import { Note } from "./say";
import { KindPicture } from "./values";

export type OpenTo = "people" | "signin" | "public";

const MODES: Record<OpenTo, { icon: typeof Lock; label: string; help: string }> = {
  people: { icon: Lock, label: "Only people with access", help: "The people listed below." },
  signin: { icon: Building2, label: "Anyone with an account here", help: "Everyone who can sign in to this portal." },
  public: { icon: Globe, label: "Anyone on the internet", help: "No sign-in. Search engines can list it." },
};
const ORDER: OpenTo[] = ["people", "signin", "public"];

export interface OpenPlace {
  id: string;
  /** "Public site" */
  name: string;
  /** In a sentence: "the public site". */
  called: string;
  address: string;
  to: OpenTo;
}

export interface AccessOpenProps {
  title: string;
  places: OpenPlace[];
  canChange?: boolean;
  /** Settles once it is saved, or is refused with the reason. */
  onChange: (place: OpenPlace, to: OpenTo) => Promise<unknown>;
  /** What the whole internet would see: names, forms and numbers, one line each. */
  exposes?: (place: OpenPlace) => ReactNode[];
  /** Opens it the way a visitor sees it. */
  onVisit?: (place: OpenPlace) => void;
}

/** Who can open each address of something, whoever is on its list. Making one public is a step of its own. */
export function AccessOpen({ title, places, canChange = false, ...rest }: AccessOpenProps) {
  const heading = useId();
  const [editing, setEditing] = useState("");
  const list = useRef<HTMLUListElement>(null);
  const close = (place: OpenPlace, to?: OpenTo) => {
    setEditing("");
    if (to) toast({ text: `${place.name}: ${MODES[to].label.toLowerCase()}` });
    setTimeout(() => list.current?.querySelector<HTMLElement>(`[data-place="${CSS.escape(place.id)}"] button`)?.focus());
  };
  return (
    <section aria-labelledby={heading} className="grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-3 rounded-md border bg-card p-3.5">
      <h3 id={heading} className="text-base font-semibold">{title}</h3>
      <ul ref={list} className="min-w-0">
        {places.map((p) => (
          <li key={p.id} data-place={p.id} className="border-b last:border-b-0">
            <AccessLine picture={<KindPicture icon={MODES[p.to].icon} size="large" />} name={<><b>{p.name}</b>: {MODES[p.to].label.toLowerCase()}</>} detail={`${p.address}. ${MODES[p.to].help}`}>
              {canChange && editing !== p.id && <Button type="button" variant="outline" aria-label={`Change who can open ${p.called}`} onClick={() => setEditing(p.id)}>Change…</Button>}
            </AccessLine>
            {editing === p.id && <Change place={p} onDone={(to) => close(p, to)} {...rest} />}
          </li>
        ))}
      </ul>
    </section>
  );
}

function useSaving(place: OpenPlace, onChange: AccessOpenProps["onChange"], onDone: (to: OpenTo) => void) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const save = async (to: OpenTo) => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      await onChange(place, to);
      onDone(to);
    } catch (e) {
      setFailure(e instanceof Error && e.message ? e.message : "The connection dropped.");
      setBusy(false);
    }
  };
  return { busy, failure, save };
}

function Change({ place, onChange, exposes, onVisit, onDone }: Pick<AccessOpenProps, "onChange" | "exposes" | "onVisit"> & { place: OpenPlace; onDone: (to?: OpenTo) => void }) {
  const [to, setTo] = useState(place.to);
  const [asking, setAsking] = useState(false);
  const { busy, failure, save } = useSaving(place, onChange, onDone);
  const opens = to === "public" && place.to !== "public";
  return (
    <Form onSubmit={() => (opens ? setAsking(true) : void save(to))} className="mb-2.5 gap-3 rounded-md bg-muted p-3" onKeyDown={(e) => { if (e.key === "Escape" && !busy && !asking) onDone(); }}>
      <RadioField label={`Who can open ${place.called}`} required value={to} onChange={setTo} options={ORDER.map((value) => ({ value, label: MODES[value].label, help: MODES[value].help }))} />
      {opens && <Exposed lines={exposes?.(place) ?? []} onVisit={onVisit && (() => onVisit(place))} />}
      {failure && <Note tone="error" title="It was not changed.">{failure} The same people as before can open it.</Note>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" busy={busy && "Saving…"} disabled={to === place.to}>{opens ? "Make it public…" : "Save"}</Button>
        <Button type="button" variant="ghost" disabled={busy} onClick={() => onDone()}>Cancel</Button>
      </div>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Make ${place.address} public?`}
        confirmLabel="Make it public"
        description={
          <>
            <p>From now on anyone on the internet can open <b>{place.address}</b>, without signing in.</p>
            <p className="mt-2">You can close it again at any time. What someone saved or a search engine copied stays with them.</p>
          </>
        }
        onConfirm={() => { setAsking(false); void save("public"); }}
      />
    </Form>
  );
}

function Exposed({ lines, onVisit }: { lines: ReactNode[]; onVisit?: () => void }) {
  if (lines.length === 0 && !onVisit) return null;
  return (
    <div className="rounded-md border bg-card px-3 py-2.5 wrap-anywhere">
      <b>What the whole internet would see</b>
      <ul className="my-1 grid list-disc gap-1 pl-5">{lines.map((l, i) => <li key={i}>{l}</li>)}</ul>
      {onVisit && <Button type="button" variant="link" className="px-0" onClick={onVisit}>Look at it as a visitor</Button>}
    </div>
  );
}
