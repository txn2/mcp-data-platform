import { useState, type ReactNode } from "react";
import { Copy, Pencil, Share2, Trash2 } from "lucide-react";

import { toastWithUndo, undoChange } from "@/api/changes";
import { useChangeReport, useDeleteReport, useSavedAgain, type SavedReport } from "@/api/portal/hooks/savedReports";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { toast } from "@/lib/toast";
import { Chips } from "@/pages/inbox/Chips";
import { sameReport, type ReportLook } from "./reportAddress";
import { SaveSheet, type Asking } from "./SaveSheet";

const sayShared = (r: SavedReport) => {
  const by = r.can_change ? "" : ` by ${r.owner.name || r.owner.email}`;
  if (r.shared === "everyone") return `Shared with everyone${by}`;
  return r.shared === "project" ? `Shared with the team of ${r.shared_with?.name ?? "a project"}${by}` : "Only you can open it";
};

interface Props {
  reports: SavedReport[];
  look: ReportLook;
  /** The choices as they are saved, with those the server made. */
  whole: ReportLook;
  /** On the page of a project: it starts as the one to share with. */
  project?: string;
  onLook: (look: ReportLook) => void;
  /** What is done with the report as it is now: a link to it, and its file. */
  children?: ReactNode;
}

/** The reports that were kept, above the choices, and what can be done with the one that is open (#3739). */
export function SavedReports({ reports, look, whole, project, onLook, children }: Props) {
  const [asking, setAsking] = useState<Asking | null>(null);
  const open = reports.find((r) => r.id === look.saved);
  const show = (r: SavedReport) => onLook({ ...r.look, saved: r.id });
  const choose = (id: string) => { const next = reports.find((r) => r.id === id); if (next) show(next); else onLook({ dates: "month" }); };
  return (
    <>
      {reports.length > 0 && <Chips label="Saved reports" value={open?.id ?? ""} onChange={choose} chips={[{ value: "", label: "New report" }, ...reports.map((r) => ({ value: r.id, label: r.name }))]} />}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {open ? <Open of={open} look={look} whole={whole} onShow={show} onCopy={() => setAsking({ does: "copy", of: open })} /> : <New onSave={() => setAsking({ does: "save" })} />}
        {children}
        {open && <More of={open} onAsk={setAsking} onGone={() => onLook({ ...look, saved: undefined })} />}
      </div>
      {asking && <SaveSheet asking={asking} look={whole} project={project} onClose={() => setAsking(null)} onSaved={show} />}
    </>
  );
}

const Titled = ({ title, children }: { title: string; children: ReactNode }) => (
  <div className="min-w-0 flex-1 max-md:basis-full">
    <h2 className="text-base font-semibold wrap-anywhere">{title}</h2>
    <p className="text-sm text-muted-foreground">{children}</p>
  </div>
);

const New = ({ onSave }: { onSave: () => void }) => (
  <>
    <Titled title="New report">Not saved</Titled>
    <Button type="button" variant="outline" onClick={onSave}>Save report…</Button>
  </>
);

/** Whether the choices are still those that were saved, and what can be done when they are not. */
function Open({ of, look, whole, onShow, onCopy }: { of: SavedReport; look: ReportLook; whole: ReportLook; onShow: (r: SavedReport) => void; onCopy: () => void }) {
  const change = useChangeReport();
  const changed = !sameReport(of.look, look);
  const keep = () => change.mutate({ id: of.id, look: whole }, {
    onSuccess: (r) => { onShow(r); toast({ text: `Report “${r.name}” saved` }); },
    onError: (e) => toast({ text: `The report could not be saved: ${e.message}` }),
  });
  return (
    <>
      <Titled title={of.name}>{sayShared(of)}{changed && <span className="font-medium text-warn"> · Changed, not saved</span>}</Titled>
      {changed && of.can_change && <Button type="button" busy={change.isPending && "Saving…"} onClick={keep}>Save changes</Button>}
      {changed && <Button type="button" variant="outline" onClick={() => onShow(of)}>Discard changes</Button>}
      {!of.can_change && <Button type="button" variant="outline" onClick={onCopy}>Save a copy…</Button>}
    </>
  );
}

/** What its owner does with it, and an administrator with one that is shared. */
function More({ of, onAsk, onGone }: { of: SavedReport; onAsk: (what: Asking) => void; onGone: () => void }) {
  const remove = useDeleteReport();
  const again = useSavedAgain();
  if (!of.can_delete) return null;
  const drop = () => remove.mutate(of.id, {
    onSuccess: ({ undo }) => { onGone(); toastWithUndo(`Report “${of.name}” deleted`, undo && (() => undoChange(undo)), again, `Report “${of.name}” restored`); },
    onError: (e) => toast({ text: `The report could not be deleted: ${e.message}` }),
  });
  const own = [
    { id: "rename", label: "Rename…", icon: Pencil, onSelect: () => onAsk({ does: "edit", of }) },
    { id: "share", label: "Share…", icon: Share2, onSelect: () => onAsk({ does: "edit", of }) },
    { id: "copy", label: "Save a copy…", icon: Copy, onSelect: () => onAsk({ does: "copy", of }) },
  ];
  return <ActionMenu label="More actions for this report" variant="outline" groups={of.can_change ? [own] : []} destructive={[{ id: "delete", label: "Delete", icon: Trash2, onSelect: drop }]} />;
}
