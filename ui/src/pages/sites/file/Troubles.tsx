import { Copy, Download } from "lucide-react";

import type { Site } from "@/api/sites/site";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { saveBlob } from "@/lib/download";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { baseOf } from "../files/kinds";
import { PersonName } from "../frame/SiteHead";
import { CombineSheet } from "./CombineSheet";
import type { TextOfFile } from "./useTextOfFile";

/** Which window is open over the text. */
export type Window = "" | "save" | "discard" | "combine" | "mine" | "theirs" | "uses";

/** What somebody else did to the file, or to this person's access, while the text was written. */
export function Troubles({ site, path, file, onOpen }: { site: Site; path: string; file: TextOfFile; onOpen: (window: Window) => void }) {
  const t = file.trouble;
  if (!t) return null;
  if (t.is === "lost") {
    return (
      <Note tone="warn" title="You no longer have access to edit this site">
        Your access was removed. Your changes have not been saved. Copy your text before you leave this page. <PersonName email={site.owner_email} /> can restore your access.
        <div className="mt-2 flex flex-wrap gap-2"><Button type="button" variant="outline" onClick={() => copyText(file.text, "Your text")}><Copy aria-hidden />Copy text</Button><Button type="button" variant="outline" onClick={() => saveBlob(new Blob([file.text], { type: "text/plain" }), baseOf(path))}><Download aria-hidden />Download text</Button></div>
      </Note>
    );
  }
  if (t.is === "deleted") return <Note tone="warn" title={<><PersonName email={t.by} /> deleted this file in release {sayCount(t.release)}.</>}>Saving creates the file again with your text.</Note>;
  return (
    <Note tone="warn" title={<><PersonName email={t.by} /> changed this file{t.at && <> <When at={t.at} /></>}, in release {sayCount(t.release)}.</>}>
      Your changes have not been saved. Merge the two versions or choose one of them.
      <div className="mt-2 flex flex-wrap gap-2"><Button type="button" onClick={() => onOpen("combine")}>Merge…</Button><Button type="button" variant="outline" onClick={() => onOpen("mine")}>Use my version…</Button><Button type="button" variant="outline" onClick={() => onOpen("theirs")}>Use the other version…</Button></div>
    </Note>
  );
}

interface Question { title: string; text: string; act: string; no: string; run: () => void }

/** What is asked before the text is thrown away or replaced. */
export function Questions({ open, path, file, onClose }: { open: Window; path: string; file: TextOfFile; onClose: () => void }) {
  const t = file.trouble?.is === "changed" ? file.trouble : null;
  const take = (text: string, said: string) => {
    file.settle(text);
    onClose();
    toast({ text: said });
  };
  if (open === "combine" && t) return <CombineSheet path={path} by={t.by} combined={t.combined} onClose={onClose} onUse={(text) => take(text, text === t.text ? "The file is now the same as the other version. There is nothing to save." : "The versions were merged. Check the text, then save it.")} />;
  const questions: Partial<Record<Window, Question>> = {
    discard: { title: "Discard your changes?", text: "Your text is replaced with the saved version. This cannot be undone.", act: "Discard changes", no: "Keep editing", run: () => { file.discard(); onClose(); } },
    mine: { title: "Use your version?", text: "The other person’s changes are not included in your text. After you save, they are only in the earlier release.", act: "Use my version", no: "Cancel", run: () => take(file.text, "Your version is selected. Save it to publish it to dev.") },
    theirs: { title: "Use the other version?", text: "Your unsaved changes will be lost. This cannot be undone.", act: "Use the other version", no: "Cancel", run: () => take(t?.text ?? file.saved, "Replaced with the other version") },
  };
  const q = questions[open];
  return q && <ConfirmDialog open onOpenChange={(on) => !on && onClose()} title={q.title} description={q.text} confirmLabel={q.act} cancelLabel={q.no} onConfirm={q.run} />;
}
