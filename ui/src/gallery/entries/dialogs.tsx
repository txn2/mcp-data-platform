import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { RadioField } from "@/components/ui/choice-field";
import { SizeField } from "@/components/ui/quantity-field";
import { Scrolls } from "@/components/ui/scrolls";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { LONG_NAME, type GalleryEntry } from "../types";

function NewProject({ fails = false }: { fails?: boolean }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [what, setWhat] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const send = () => {
    setBusy(true);
    setTimeout(() => {
      setBusy(false);
      setFailed(fails);
      setOpen(fails);
    }, 500);
  };
  return (
    <>
      <Button onClick={() => { setName(""); setWhat(""); setFailed(false); setOpen(true); }}>{fails ? "New project, refused" : "New project"}</Button>
      <Sheet
        open={open}
        onClose={() => setOpen(false)}
        title="New project"
        dirty={name !== "" || what !== ""}
        busy={busy}
        onSubmit={send}
        failure={failed && <><b>The project was not created</b><div>The connection dropped. Everything you typed is still here.</div></>}
        footer={<><Button type="button" variant="outline" disabled={busy} onClick={() => setOpen(false)}>Cancel</Button><Button type="submit" busy={busy ? "Creating…" : undefined}>{failed ? "Try again" : "Create project"}</Button></>}
      >
        <TextField label="Name" required max={120} example="Store openings" value={name} onChange={setName} />
        <TextAreaField label="Purpose" max={1000} help="Describe the project in one or two sentences." value={what} onChange={setWhat} />
      </Sheet>
    </>
  );
}

function UploadLink() {
  const [at, setAt] = useState(-1);
  const [folder, setFolder] = useState("Store openings");
  const [big, setBig] = useState<number | null>(50 * 1024 ** 2);
  const last = at === 1;
  return (
    <>
      <Button variant="outline" onClick={() => setAt(0)}>New upload link</Button>
      <Sheet
        open={at >= 0}
        onClose={() => setAt(-1)}
        title="New upload link"
        dirty
        steps={{ names: ["Where", "Limits"], at: Math.max(at, 0), onBack: () => setAt(0) }}
        onSubmit={() => setAt(last ? -1 : 1)}
        footer={<><Button type="button" variant="outline" onClick={() => setAt(at - 1)}>{last ? "Back" : "Cancel"}</Button><Button type="submit">{last ? "Create link" : "Continue"}</Button></>}
      >
        {last ? <SizeField label="Largest file" required min={1024 ** 2} max={1024 ** 3} units={["MB", "GB"]} value={big} onChange={setBig} /> : <TextField label="Folder" required value={folder} onChange={setFolder} />}
      </Sheet>
    </>
  );
}

function CloseItem() {
  const [open, setOpen] = useState(false);
  const [how, setHow] = useState<"done" | "drop" | null>("done");
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Close W-142</Button>
      <Sheet
        open={open}
        onClose={() => setOpen(false)}
        kind="small"
        title="Close W-142"
        about={LONG_NAME}
        dirty={how !== "done"}
        onSubmit={() => setOpen(false)}
        footer={<><Button type="button" variant="outline" onClick={() => setOpen(false)}>Cancel</Button><Button type="submit">{how === "drop" ? "Close as dropped" : "Close as done"}</Button></>}
      >
        <RadioField label="How did it end?" required value={how} onChange={setHow} options={[{ value: "done", label: "Done", help: "The work was finished." }, { value: "drop", label: "Dropped", help: "It is no longer needed." }]} />
      </Sheet>
    </>
  );
}

function EditDetails() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("Opening checklist.pdf");
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Edit details</Button>
      <Sheet
        open={open}
        onClose={() => setOpen(false)}
        kind="side"
        title="Edit details"
        about="Opening checklist.pdf"
        startAt="title"
        dirty={name !== "Opening checklist.pdf"}
        question={{ title: "Close without saving?", text: "Your changes are not kept.", leave: "Close without saving", stay: "Keep editing" }}
        onSubmit={() => setOpen(false)}
        footer={<><Button type="button" variant="outline" onClick={() => setOpen(false)}>Cancel</Button><Button type="submit" reason={name === "Opening checklist.pdf" ? "You have not changed anything." : undefined}>Save</Button></>}
      >
        <TextField label="Name" required max={255} value={name} onChange={setName} />
        {Array.from({ length: 12 }, (_, i) => <p key={i}>Line {i + 1} of what is known about the file.</p>)}
      </Sheet>
    </>
  );
}

/** One document, which takes the whole of the sheet and scrolls by itself. */
function OneDocument() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Look at a document</Button>
      <Sheet open={open} onClose={() => setOpen(false)} wide fills title="Opening checklist" about="Version 3" footer={<Button type="button" variant="outline" onClick={() => setOpen(false)}>Close</Button>}>
        <Scrolls label="The document" className="min-h-0 flex-1 px-5 py-4">{Array.from({ length: 60 }, (_, i) => <p key={i}>Line {i + 1} of the document.</p>)}</Scrolls>
      </Sheet>
    </>
  );
}

function Older() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>Older dialog</Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader><DialogTitle>Move 3 files</DialogTitle><DialogDescription>They keep their links.</DialogDescription></DialogHeader>
          <DialogFooter><Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button><Button onClick={() => setOpen(false)}>Move 3 files</Button></DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

export const dialogs: GalleryEntry = {
  id: "dialogs",
  title: "Dialogs and sheets",
  covers: ["sheet", "sheet-buttons", "dialog", "scrolls"],
  use: "To add or change something small enough not to need its own page. The title says what will happen, and the button repeats it.",
  avoid: "Never open one dialog from another. More than about eight fields, or anything people link to, is a page. The older dialog is for pages not yet redesigned.",
  specimens: [
    { name: "A form in the middle", show: () => <><NewProject /><NewProject fails /></> },
    { name: "Several steps", show: () => <UploadLink /> },
    { name: "A short question", show: () => <CloseItem /> },
    { name: "Beside the page", show: () => <EditDetails /> },
    { name: "One document", show: () => <OneDocument /> },
    { name: "Long text in a small box", show: () => <Scrolls label="Notice" className="max-h-24 max-w-90 rounded-md border bg-muted px-3 py-2">{"Every store is listed with its sales, returns and exchanges for the week. ".repeat(8)}</Scrolls> },
    { name: "On pages not yet redesigned", show: () => <Older /> },
  ],
};
