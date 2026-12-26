import { lazy, Suspense, useRef, useState, type Ref } from "react";
import { Maximize2, Pencil } from "lucide-react";

import { ExpandedView } from "@/components/ui/expanded-view";
import { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import type { SourceEditorHandle } from "@/components/SourceEditor";
import { Button } from "@/components/ui/button";
import { BarButton } from "@/components/ui/code-bar";
import { LoadingRows } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { useElementWidth } from "@/hooks/useElementWidth";
import { CT } from "@/lib/contentType";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { MAY_NOT_WRITE } from "../parts/useMayWrite";
import { useParams } from "../parts/useParams";
import { titleOf } from "../words";
import { AskSave } from "./AskSave";
import { isForm, stays, whyNoTry } from "./codeWords";
import { Newer } from "./Newer";
import { PreviewForm } from "./PreviewForm";
import { ResultCard } from "./ResultCard";
import { TrySheet } from "./TrySheet";
import { useCode, type Code, type Work } from "./useCode";

const SourceEditor = lazy(() => import("@/components/SourceEditor").then((m) => ({ default: m.SourceEditor })));

/** The room that a result needs beside the code. */
const ROOM = 900;

type Asking = "try" | "write" | "discard" | null;

function Standing({ one, code }: { one: One; code: Code }) {
  const { can, writes, row } = one;
  const why = writes ? !row.library && whyNoTry(one) : can && MAY_NOT_WRITE;
  return (
    <div className="min-w-0 flex-1 max-md:basis-full">
      <h3 className="text-base font-semibold" aria-live="polite">{code.dirty ? "Not saved" : `Version ${sayCount(one.full.contract.version)}`}</h3>
      <p className="text-xs text-muted-foreground">{code.dirty ? `${stays(one)} until you save.` : <>Saved <When at={row.updated_at} />.{!writes && " You can read the code."}</>}</p>
      {why && <p className="text-xs text-muted-foreground">{why}</p>}
    </div>
  );
}

/** Before editing: try it, or start to change it. Then: discard, check, try and save. */
function Actions({ one, code, onAsk }: { one: One; code: Code; onAsk: (what: Asking) => void }) {
  const { dirty, editing, busy, newer } = code;
  if (!one.writes) return null;
  const tries = !one.row.library && <Button type="button" variant="outline" disabled={busy || whyNoTry(one) !== ""} onClick={() => onAsk("try")}>Try…</Button>;
  if (!editing) return <div className="flex flex-wrap gap-2">{tries}<Button type="button" variant="outline" disabled={busy} onClick={() => code.setEditing(true)}><Pencil aria-hidden />Edit</Button></div>;
  return (
    <div className="flex flex-wrap gap-2">
      <Button type="button" variant="outline" disabled={busy} onClick={() => (dirty ? onAsk("discard") : code.setEditing(false))}>{dirty ? "Discard…" : "Done"}</Button>
      <Button type="button" variant="outline" disabled={busy} onClick={() => void code.check()}>Check</Button>
      {tries}
      {!newer && <Button type="button" disabled={busy || !dirty} onClick={code.save}>Save</Button>}
    </div>
  );
}

interface EditorProps {
  one: One;
  code: Code;
  marked: number[] | undefined;
  full: ReturnType<typeof useExpandedView>;
  editor: Ref<SourceEditorHandle>;
}

function Editor({ one, code, marked, full, editor }: EditorProps) {
  return (
    <Suspense fallback={<div className="p-3"><LoadingRows rows={12} /></div>}>
      <SourceEditor
        ref={editor}
        fill
        content={code.text}
        contentType={CT.python}
        fileName={`${one.row.name}.star`}
        readOnly={!code.editing || code.busy}
        onChange={code.write}
        onSave={one.writes && !code.newer ? code.save : undefined}
        markedLines={marked}
        tools={
          <>
            {one.writes && isForm(code.text) && <PreviewForm id={one.id} text={code.text} />}
            {!full.expanded && <BarButton onClick={full.expand}><Maximize2 aria-hidden />Full screen</BarButton>}
          </>
        }
      />
    </Suspense>
  );
}

const between = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => from + i);

/** The lines that are marked: those of the address, until the reader goes to others. */
function useLines(one: One) {
  const { get } = useParams(one.currentPath, one.go);
  const named = Number(get("line"));
  const editor = useRef<SourceEditorHandle>(null);
  const box = useRef<HTMLDivElement>(null);
  const [marked, setMarked] = useState<number[] | undefined>(() => (named > 0 ? [named] : undefined));
  const goTo = (from: number, to = from) => {
    setMarked(between(from, to));
    editor.current?.goToLine(from);
    box.current?.scrollIntoView({ block: "nearest" });
  };
  return { editor, box, marked, goTo };
}

/** The windows over the code: trying it, discarding the changes, and what a save asks. */
function Over({ one, code, asking, onAsk }: { one: One; code: Code; asking: Asking; onAsk: (what: Asking) => void }) {
  const close = () => onAsk(null);
  const drop = () => {
    close();
    code.drop();
    code.close();
    toast({ text: "Your changes are discarded" });
  };
  return (
    <>
      {(asking === "try" || asking === "write") && <TrySheet one={one} code={code} writes={asking === "write"} onClose={close} />}
      <ConfirmDialog
        open={asking === "discard"}
        onOpenChange={close}
        title="Discard your changes?"
        description={<p>The code goes back to version {sayCount(one.full.contract.version)}. This cannot be undone.</p>}
        confirmLabel="Discard changes"
        cancelLabel="Keep editing"
        onConfirm={drop}
      />
      <AskSave one={one} code={code} />
    </>
  );
}

function Outcomes({ one, code, beside, onLine, onAsk }: { one: One; code: Code; beside: boolean; onLine: (from: number, to?: number) => void; onAsk: (what: Asking) => void }) {
  const { outcome } = code;
  if (!outcome) return null;
  const again: Record<Work, () => void> = { try: () => onAsk("try"), check: () => void code.check(), save: code.save };
  return (
    <div className={cn("flex min-w-0 flex-col", beside ? "sticky top-3 max-h-[calc(100dvh-2rem)] self-start" : "order-first")}>
      <ResultCard one={one} outcome={outcome} dirty={code.dirty} onLine={onLine} onAgain={(work) => again[work]()} onTry={(writes) => onAsk(writes ? "write" : "try")} onSave={code.save} onClose={code.close} />
    </div>
  );
}

/** The code of an automation, to read and to change, with what a check or a try found beside it (#3406). */
export function SourcePart({ one }: { one: One }) {
  const code = useCode(one);
  const lines = useLines(one);
  const full = useExpandedView();
  const place = useRef<HTMLDivElement>(null);
  const beside = useElementWidth(place) >= ROOM;
  const [asking, setAsking] = useState<Asking>(null);
  const { expanded } = full;
  return (
    <ExpandedView expanded={expanded} title={`The code of ${titleOf(one.row)}`} onClose={full.close}>
      <div ref={place} className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3", code.outcome && beside && "grid-cols-[minmax(0,1fr)_23rem]", expanded && "min-h-0 flex-1")}>
        {code.newer && !code.busy && <Newer one={one} code={code} className="col-span-full" />}
        <section ref={lines.box} aria-label="Source" className={cn("flex min-w-0 flex-col overflow-hidden rounded-lg border bg-card", expanded ? "h-full min-h-96" : "h-[max(26rem,calc(100dvh-17rem))]")}>
          <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
            <Standing one={one} code={code} />
            <Actions one={one} code={code} onAsk={setAsking} />
          </div>
          <Editor one={one} code={code} marked={lines.marked} full={full} editor={lines.editor} />
        </section>
        <Outcomes one={one} code={code} beside={beside} onLine={lines.goTo} onAsk={setAsking} />
      </div>
      <Over one={one} code={code} asking={asking} onAsk={setAsking} />
    </ExpandedView>
  );
}
