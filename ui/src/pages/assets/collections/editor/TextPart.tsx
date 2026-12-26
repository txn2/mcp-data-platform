import { useState } from "react";
import { Pencil, Plus } from "lucide-react";

import { MarkdownEditor } from "@/components/MarkdownEditor";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { startOfText } from "../Sections";

const SHOWN = 380;

/** Formatted text that stays folded until somebody changes it: an editor for each section at once would be a wall. */
export function TextPart({ label, noun, of = "", value, max, onChange, onSave }: {
  label: string;
  /** "introduction" or "text". */
  noun: string;
  /** The section it belongs to, for the names of the buttons. */
  of?: string;
  value: string;
  max: number;
  onChange: (text: string) => void;
  onSave: () => void;
}) {
  const [open, setOpen] = useState(false);
  if (open) {
    return (
      <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
        <span className="font-semibold">{label}</span>
        <MarkdownEditor label={of ? `${label} of ${of}` : label} value={value} onChange={onChange} max={max} minHeight="180px" onSave={onSave} />
        <div><Button type="button" variant="ghost" onClick={() => setOpen(false)}>Close the text editor</Button></div>
      </div>
    );
  }
  const Icon = value ? Pencil : Plus;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      {value && <><span className="font-semibold">{label}</span><MarkdownRenderer content={startOfText(value, SHOWN)} bare /></>}
      <div><Button type="button" variant="ghost" aria-label={of ? `${value ? "Edit" : "Add"} ${noun}, ${of}` : undefined} onClick={() => setOpen(true)}><Icon aria-hidden />{value ? "Edit" : "Add"} {noun}</Button></div>
    </div>
  );
}
