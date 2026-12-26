import { useEffect, useRef, useState } from "react";
import { CircleCheck } from "lucide-react";

import type { Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { Button } from "@/components/ui/button";
import { Note, Say } from "@/components/ui/say";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import type { useSignIn } from "../signIn";
import { pageOf } from "../words";
import { NoCatalog } from "./NoCatalog";
import type { Saved } from "./useSaving";

function whatNow(saved: Saved): string {
  if (saved.waiting_for?.length) return "It works after the value of its secret is entered.";
  return saved.unsigned ? "Someone must sign in once. Calls fail until then." : "People can use it if their persona allows it.";
}

interface Props {
  kind: ConnectionKind;
  name: string;
  isNew: boolean;
  saved: Saved;
  /** As it was saved. */
  config: Config;
  signIn: ReturnType<typeof useSignIn>;
  go: (path: string) => void;
}

/** After saving: whether it can be used, and what is left to do. */
export function SavedPage(props: Props) {
  const { kind, name, isNew, saved, signIn, config } = props;
  const title = useRef<HTMLDivElement>(null);
  useEffect(() => title.current?.focus(), []);
  return (
    <div ref={title} tabIndex={-1} className="outline-none">
      <Say icon={CircleCheck} title={`${nameInTitle(name, "connection")} was ${isNew ? "added" : "saved"}`} actions={<Next {...props} />}>{whatNow(saved)}</Say>
      {signIn.error && <Note tone="error" title="The sign-in could not be started.">{signIn.error}</Note>}
      <NoCatalog kind={kind} config={config} />
    </div>
  );
}

function Next({ kind, name, isNew, saved, signIn, go }: Props) {
  const [undoing, setUndoing] = useState(false);
  const [failed, setFailed] = useState("");
  const open = () => go(pageOf({ kind, name }));
  const undo = async () => {
    setUndoing(true);
    try {
      await saved.undo?.();
      toast({ text: `The previous settings of “${name}” were restored.` });
      open();
    } catch (e) {
      setFailed((e as Error).message);
      setUndoing(false);
    }
  };
  return (
    <>
      {saved.unsigned && <Button type="button" busy={signIn.going && "Opening the sign-in page…"} onClick={signIn.start}>Sign in</Button>}
      <Button type="button" variant={saved.unsigned ? "outline" : "default"} onClick={open}>Open connection</Button>
      {isNew && <Button type="button" variant="outline" onClick={() => go("/admin/personas")}>Manage access</Button>}
      {saved.undo && <Button type="button" variant="outline" busy={undoing && "Undoing…"} onClick={() => void undo()}>Undo</Button>}
      {failed && <Note tone="error" title="The change could not be undone.">{failed}</Note>}
    </>
  );
}
