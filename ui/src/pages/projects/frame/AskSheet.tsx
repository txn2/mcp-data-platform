import { useRef } from "react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";

/** A question before something is done. The cursor starts on the answer that changes nothing. */
export function AskSheet({ title, act, no = "Cancel", danger, busy, failure, onClose, onAct, children }: {
  title: string;
  /** Left out where there is nothing to do but read it. */
  act?: string;
  no?: string;
  /** It deletes something. */
  danger?: boolean;
  /** What it is doing, while it does. */
  busy?: string | false;
  failure?: string | null | false;
  onClose: () => void;
  onAct?: () => void;
  children: React.ReactNode;
}) {
  const safe = useRef<HTMLButtonElement>(null);
  return (
    <Sheet
      open
      kind="question"
      title={title}
      safe={safe}
      busy={Boolean(busy)}
      onClose={onClose}
      failure={failure && <Note tone="error">{failure}</Note>}
      footer={<><Button ref={safe} type="button" variant="outline" disabled={Boolean(busy)} onClick={onClose}>{no}</Button>{act && <Button type="button" variant={danger ? "destructive" : "default"} busy={busy || undefined} onClick={onAct}>{act}</Button>}</>}
    >
      {children}
    </Sheet>
  );
}
