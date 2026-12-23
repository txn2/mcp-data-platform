import { useEffect, useId, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import { folderName } from "../parts/pathRules";
import type { NameEdit } from "./Listing";

/** The name field a rename or a new folder is typed into. A folder is saved
 * under a name the rules accept, shown before it is saved (#3544). */
export function NameField({ edit }: { edit: NameEdit }) {
  const ref = useRef<HTMLInputElement>(null);
  const done = useRef(false);
  const noteId = useId();
  const [typed, setTyped] = useState(edit.initial);
  const unusable = edit.folder && typed !== edit.initial && folderName(typed) === "";
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.focus();
    // The name without its extension is what a rename usually changes.
    const dot = el.value.lastIndexOf(".");
    el.setSelectionRange(0, dot > 0 ? dot : el.value.length);
  }, []);
  const finish = (then: () => void) => {
    if (done.current) return;
    done.current = true;
    then();
  };
  const cancel = () => finish(edit.onCancel);
  const commit = () => finish(() => edit.onCommit(typed));
  return (
    <div className="w-full min-w-0">
      <input
        ref={ref}
        value={typed}
        onChange={(e) => setTyped(e.target.value)}
        aria-label="Name"
        aria-invalid={unusable || undefined}
        aria-describedby={edit.folder ? noteId : undefined}
        data-testid="name-field"
        className={cn("h-[22px] w-full rounded border bg-card px-1 outline-none", unusable ? "border-destructive" : "border-primary")}
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          e.stopPropagation();
          // A name nothing can be kept of stays in the field with the reason.
          if (e.key === "Enter" && !unusable) commit();
          if (e.key === "Escape") cancel();
        }}
        onBlur={() => (unusable ? cancel() : commit())}
      />
      {edit.folder && <FolderNameNote id={noteId} typed={typed} initial={edit.initial} />}
    </div>
  );
}

/** FolderNameNote says what a folder's name may hold, or the name it will be saved as. */
function FolderNameNote({ id, typed, initial }: { id: string; typed: string; initial: string }) {
  const saved = folderName(typed);
  const cls = "mt-1 text-xs whitespace-normal";
  if (typed === initial || saved === typed) {
    return (
      <p id={id} className={cn(cls, "text-muted-foreground")}>
        Lowercase letters, digits and hyphens, up to 31 characters.
      </p>
    );
  }
  if (!saved) {
    return (
      <p id={id} role="alert" className={cn(cls, "text-destructive")}>
        Use at least one letter or digit, such as spring-photos.
      </p>
    );
  }
  return (
    <p id={id} aria-live="polite" className={cn(cls, "text-muted-foreground")}>
      Saved as <span className="font-mono break-all text-foreground">{saved}</span>
    </p>
  );
}
