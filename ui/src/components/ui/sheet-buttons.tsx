import type { ReactNode } from "react";

import { Button } from "./button";

/** The two buttons of a sheet: leave it, and do it. */
export function SheetButtons({ busy = false, doing = "Saving…", no = "Cancel", danger = false, disabled, reason, onClose, children }: {
  busy?: boolean;
  /** Said while it is sent. */
  doing?: string;
  no?: string;
  danger?: boolean;
  disabled?: boolean;
  /** Why it cannot be done now. */
  reason?: string;
  onClose: () => void;
  children: ReactNode;
}) {
  return (
    <>
      <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{no}</Button>
      <Button type="submit" variant={danger ? "destructive" : "default"} disabled={disabled} reason={reason} busy={busy && doing}>{children}</Button>
    </>
  );
}
