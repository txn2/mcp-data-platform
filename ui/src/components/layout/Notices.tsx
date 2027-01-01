import { MailWarning, RefreshCw, WifiOff, type LucideIcon } from "lucide-react";
import { useEffect, useState, useSyncExternalStore } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { currentBuildWatch, readerIsBusy, type BuildWatch } from "@/lib/buildWatch";
import { useLive } from "@/lib/liveUpdates";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";

// BuildNotice is the one line a page shows when the platform was upgraded
// while it was open and reloading now would cost the reader something (#2727):
// unsaved changes or an open dialog. Otherwise the page moves to the new build
// at the next navigation and this shows nothing. It also shows when a reload
// for the new build came back on the old one, which is never retried by itself.

/** How often an open notice re-reads whether the reader is still busy. */
export const BUSY_POLL_MS = 1000;

export function BuildNotice({
  watch = currentBuildWatch(),
  isBusy = readerIsBusy,
  reload = () => window.location.reload(),
}: {
  watch?: BuildWatch;
  isBusy?: () => boolean;
  reload?: () => void;
}) {
  const [pending, setPending] = useState(watch.pendingBuild());
  // shown stays true once the notice appeared: a reader who was busy when the
  // build changed (a dialog open) sees the notice when the dialog closes,
  // rather than it vanishing the moment they stop being busy.
  const [shown, setShown] = useState(false);
  const [putOff, setPutOff] = useState<string | null>(null);
  useEffect(() => watch.subscribe(() => setPending(watch.pendingBuild())), [watch]);
  useEffect(() => {
    if (!pending || shown) return;
    const read = () => {
      if (isBusy()) setShown(true);
    };
    read();
    const t = window.setInterval(read, BUSY_POLL_MS);
    return () => window.clearInterval(t);
  }, [pending, shown, isBusy]);
  if (!pending || pending === putOff || !(shown || watch.alreadyTried())) return null;
  return (
    <Notice icon={RefreshCw} actions={<><Button variant="outline" onClick={reload}>Reload</Button><Button variant="ghost" onClick={() => setPutOff(pending)}>Not now</Button></>}>
      <b>A new version of the portal is available.</b> Save your changes before you reload.
    </Notice>
  );
}

/** One line over the page about the portal itself. */
function Notice({ icon: Icon, warn, actions, children }: { icon: LucideIcon; warn?: boolean; actions?: React.ReactNode; children: React.ReactNode }) {
  return (
    <div role="status" className={cn("flex flex-wrap items-center gap-x-2.5 gap-y-2 border-b px-4 py-2 md:px-6", warn ? "bg-warn-surface" : "bg-selected")}>
      <Icon className="size-4 shrink-0" aria-hidden />
      <span className="min-w-0 flex-[1_1_200px]">{children}</span>
      {actions}
    </div>
  );
}

/** Whether the browser says it has a network, followed as it changes. */
const useOnline = () =>
  useSyncExternalStore(
    (changed) => {
      window.addEventListener("online", changed);
      window.addEventListener("offline", changed);
      return () => {
        window.removeEventListener("online", changed);
        window.removeEventListener("offline", changed);
      };
    },
    () => navigator.onLine,
  );

/** Shown while there is no connection. What is on the page stays. */
export function OfflineNotice() {
  const online = useOnline();
  const client = useQueryClient();
  const [trying, setTrying] = useState(false);
  if (online) return null;
  const again = () => {
    setTrying(true);
    void client.refetchQueries({ type: "active" }, { cancelRefetch: true }).finally(() => setTrying(false));
  };
  return (
    <Notice warn icon={WifiOff} actions={<Button variant="outline" busy={trying && "Connecting"} onClick={again}>Try now</Button>}>
      <b>No connection.</b> The information shown may be outdated. Reconnecting automatically.
    </Notice>
  );
}

/** Shown while new things do not arrive by themselves (#3601). Without any connection, OfflineNotice is there instead. */
export function LiveNotice() {
  const online = useOnline();
  const live = useLive();
  if (!online || live === "on") return null;
  return <Notice icon={RefreshCw}><b>Live updates are interrupted.</b> New items can take up to a minute to appear. Reconnecting automatically.</Notice>;
}

/** Shown while the sign-in service has not confirmed the reader's address: what belongs to the address stays closed until then. */
export function UnverifiedNotice() {
  const address = useAuthStore((s) => s.user?.unverified_email);
  if (!address) return null;
  return (
    <Notice warn icon={MailWarning}>
      <b>Your sign-in service has not confirmed <bdi className="wrap-anywhere">{address}</bdi>.</b> Until then, you do not have access to items owned by or shared with this address. Contact an administrator.
    </Notice>
  );
}
