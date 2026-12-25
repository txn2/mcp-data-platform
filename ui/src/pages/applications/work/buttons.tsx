import { Button } from "@/components/ui/button";
import { sentence } from "../words";

/** The two buttons under a form: going back, and the one that acts. */
export function Buttons({ onClose, act, busy, doing = "Saving…", again, reason, destructive, cancel = "Cancel", left }: {
  onClose: () => void;
  act: string;
  busy: boolean;
  /** What the button says while it works. */
  doing?: string;
  /** It did not work the last time. */
  again?: boolean;
  reason?: string;
  destructive?: boolean;
  cancel?: string;
  /** What is still to do: "2 names of 4 still need a match". */
  left?: string;
}) {
  return (
    <>
      {left && <span className="mr-auto text-xs text-muted-foreground max-md:basis-full!">{left}</span>}
      <Button type="button" variant="outline" onClick={onClose}>{cancel}</Button>
      <Button type="submit" variant={destructive ? "destructive" : "default"} busy={busy && doing} reason={reason}>{again ? "Try again" : act}</Button>
    </>
  );
}

/** Why something was not done, in the words of the server. `what` says what did not happen. */
export function refusal(what: string, error: { message?: string; detail?: string } | null, more?: React.ReactNode): React.ReactNode {
  return error ? <><b>{what}</b> {sentence(error.detail ?? error.message ?? "")}{more && <> {more}</>}</> : undefined;
}
