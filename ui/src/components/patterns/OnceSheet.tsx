import * as React from "react";
import { Check, Copy } from "lucide-react";

import { Button } from "@/components/ui/button";
import { DialogClose } from "@/components/ui/dialog";
import { Sheet } from "@/components/ui/sheet";
import { useCopy } from "@/lib/useCopy";
import { useLatest } from "@/lib/useLatest";

export interface OnceValue {
  label: string;
  value: string;
}

interface OnceSheetProps {
  title: string;
  /** Whose it is: the name of the key or the client. */
  about?: React.ReactNode;
  /** "the key", "the client ID and the secret" */
  what: string;
  /** Shown one under the other. The last one is what cannot be shown again. */
  values: OnceValue[];
  /** What is lost by closing without having copied it. */
  warning: string;
  /** What to do with it, and how long it works. */
  children?: React.ReactNode;
  onClose: () => void;
}

/**
 * A new key or secret, shown this one time. It says so before it is closed,
 * and closing it asks when the secret was not copied.
 */
export function OnceSheet({ title, about, what, values, warning, children, onClose }: OnceSheetProps) {
  const [taken, setTaken] = React.useState<string[]>([]);
  const first = React.useRef<HTMLButtonElement>(null);
  const done = React.useRef<HTMLButtonElement>(null);
  const secret = values[values.length - 1]!;
  const several = values.length > 1;
  const take = (label: string) => {
    const all = [...taken, label];
    setTaken(all);
    // On to the next one, and then out.
    requestAnimationFrame(() => {
      const next = document.querySelector<HTMLElement>("[data-once] button:not([data-taken])");
      (next ?? done.current)?.focus();
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title={title}
      about={about}
      onClose={onClose}
      dirty={!taken.includes(secret.label)}
      question={{ title: "Close without copying?", text: warning, leave: "Close", stay: "Cancel" }}
      safe={first}
      footer={<DialogClose asChild><Button ref={done} type="button" variant={taken.includes(secret.label) ? "default" : "outline"}>Done</Button></DialogClose>}
    >
      <p><b>Copy {what} now.</b> It cannot be shown again.</p>
      <div data-once className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
        {values.map((v, i) => <Value key={v.label} {...v} ref={i === 0 ? first : undefined} main={!several} taken={taken.includes(v.label)} onTaken={() => take(v.label)} />)}
      </div>
      {children}
    </Sheet>
  );
}

function Value({ ref, label, value, main, taken, onTaken }: OnceValue & { ref?: React.Ref<HTMLButtonElement>; main: boolean; taken: boolean; onTaken: () => void }) {
  const text = React.useRef<HTMLElement>(null);
  const { copied, copy } = useCopy();
  const tell = useLatest(onTaken);
  React.useEffect(() => {
    if (copied === "yes") tell.current();
    if (copied === "no" && text.current) getSelection()?.selectAllChildren(text.current);
  }, [copied, tell]);
  // Whoever copies it by hand has it too.
  const byHand = () => {
    if (getSelection()?.toString().includes(value)) onTaken();
  };
  return (
    <div className="grid min-w-0 gap-1.5" role="group" aria-label={label}>
      <span className="font-semibold">{label}</span>
      <div className="flex items-center gap-2.5 rounded-md border bg-muted px-2.5 py-2 max-md:flex-wrap">
        <code ref={text} onCopy={byHand} className="min-w-0 flex-1 basis-40 font-mono text-code break-all select-all">{value}</code>
        <Button ref={ref} type="button" variant={main && !taken ? "default" : "outline"} data-taken={taken || undefined} aria-label={`${taken ? "Copied:" : "Copy"} ${label}`} className="max-md:flex-1" onClick={() => copy(value)}>
          {taken ? <><Check aria-hidden />Copied</> : <><Copy aria-hidden />Copy</>}
        </Button>
      </div>
      <span role="status" className="sr-only">{copied === "yes" ? "Copied" : ""}</span>
      {copied === "no" && <span role="alert" className="text-xs text-destructive">The text could not be copied automatically. It is selected, so you can copy it manually.</span>}
    </div>
  );
}
