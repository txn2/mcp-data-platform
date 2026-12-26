import { useState } from "react";
import { ArrowDown, ArrowUp, ChevronsUp, FileText, Lock, Plus, TriangleAlert, X } from "lucide-react";

import { detachFiles, orderFiles, putBack, useAgainFiles, useChangeFiles, usePromptFiles, type PromptFile } from "@/api/prompts/files";
import type { PromptDetail } from "@/api/prompts/types";
import { toastWithUndo } from "@/api/changes";
import { AskForAccess } from "@/components/access/AskForAccess";
import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { KindPicture } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, Loaded } from "@/pages/connections/parts";
import { quoted, type Navigate } from "../parts/words";
import { AttachSheet } from "./AttachSheet";

const nameOf = (f: PromptFile) => f.display_name ?? f.resource_id;

/** Taking files off and putting them in another order. Each can be undone. */
function useFiles(prompt: string, files: PromptFile[]) {
  const again = useAgainFiles(prompt);
  const order = files.map((f) => f.resource_id);
  const change = useChangeFiles(prompt, (next: () => Promise<unknown>) => next());
  const failed = (e: Error) => toast({ text: `Nothing was changed: ${e.message}` });
  const move = (id: string, to: number) => {
    const next = order.filter((x) => x !== id);
    next.splice(to, 0, id);
    change.mutate(() => orderFiles(prompt, next), { onError: failed });
  };
  const detach = (f: PromptFile) => change.mutate(() => detachFiles(prompt, [f.resource_id]), {
    onError: failed,
    // One that is gone, or that the reader cannot open, cannot be attached again.
    onSuccess: () => toastWithUndo(`${f.display_name ? quoted(f.display_name) : "The file"} is detached`, f.display_name ? () => putBack(prompt, f.resource_id, order) : undefined, again),
  });
  return { move, detach };
}

/** The files each assistant that runs the prompt gets with it. */
export function FilesCard({ prompt, onNavigate }: { prompt: PromptDetail; onNavigate: Navigate }) {
  const read = usePromptFiles(prompt.id);
  const files = read.data?.data ?? [];
  const { move, detach } = useFiles(prompt.id, files);
  const [attaching, setAttaching] = useState(false);
  const [asking, setAsking] = useState<string | null>(null);
  const edits = prompt.can.edit;
  const actions = (f: PromptFile, i: number): Action[] => [
    { id: "top", label: "Move to the top", icon: ChevronsUp, reason: i === 0 ? "It is at the top" : undefined, onSelect: () => move(f.resource_id, 0) },
    { id: "up", label: "Move up", icon: ArrowUp, reason: i === 0 ? "It is at the top" : undefined, onSelect: () => move(f.resource_id, i - 1) },
    { id: "down", label: "Move down", icon: ArrowDown, reason: i === files.length - 1 ? "It is the last one" : undefined, onSelect: () => move(f.resource_id, i + 1) },
  ];
  return (
    <SectionCard title="Files that go with it" action={edits && <Button type="button" variant="outline" onClick={() => setAttaching(true)}><Plus aria-hidden />Attach files…</Button>}>
      <Loaded from={read} what="The files">
        {() => (files.length === 0
          ? <p className="text-muted-foreground">{edits ? "Attach a template or a checklist, and each assistant that runs this prompt gets it." : "None."}</p>
          : <Few items={files} few={6} label="Files that go with it" idOf={(f) => f.resource_id}>
              {(f) => <File file={f} onAsk={() => setAsking(f.resource_id)} onNavigate={onNavigate} menu={edits && <ActionMenu label={`More for ${f.display_name ?? "this file"}`} groups={[actions(f, files.indexOf(f))]} destructive={[{ id: "detach", label: "Detach", icon: X, onSelect: () => detach(f) }]} />} />}
            </Few>)}
      </Loaded>
      {attaching && <AttachSheet prompt={prompt} attached={files.map((f) => f.resource_id)} onClose={() => setAttaching(false)} />}
      {asking && <Sheet open kind="small" title="Ask for access" about="Your request goes to the owner of the file." onClose={() => setAsking(null)}><AskForAccess target={{ type: "resource", id: asking }} /></Sheet>}
    </SectionCard>
  );
}

function File({ file: f, menu, onAsk, onNavigate }: { file: PromptFile; menu: React.ReactNode; onAsk: () => void; onNavigate: Navigate }) {
  return (
    <li className="flex items-start gap-2.5 border-b py-2.5 last:border-b-0">
      <KindPicture icon={f.broken ? TriangleAlert : f.unreadable ? Lock : FileText} />
      <div className="grid min-w-0 flex-1 gap-0.5">{about(f, onAsk, onNavigate)}</div>
      {menu}
    </li>
  );
}

function about(f: PromptFile, onAsk: () => void, onNavigate: Navigate) {
  if (f.broken) return <><span className="font-medium">A file that was deleted</span><span className="text-muted-foreground">Assistants are told that it is missing.</span></>;
  if (f.unreadable) {
    return (
      <>
        <span className="font-medium">A file that you cannot open</span>
        <span className="text-muted-foreground">You do not have access to it. Your assistant does not get it either.</span>
        <Button type="button" variant="link" className="justify-self-start px-0" onClick={onAsk}>Ask for access…</Button>
      </>
    );
  }
  return (
    <>
      <InnerLink to={`/resources/${encodeURIComponent(f.resource_id)}`} go={onNavigate} className="justify-self-start">{nameOf(f)}</InnerLink>
      <span className="text-muted-foreground">Resource{f.size_bytes ? `, ${formatBytes(f.size_bytes)}` : ""}</span>
    </>
  );
}
