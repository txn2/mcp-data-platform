import { useBranding } from "@/api/portal/hooks";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { Addresses } from "./Addresses";
import { Alerts } from "./Alerts";
import { DesktopApp } from "./DesktopApp";
import { Emails } from "./Emails";
import { Keys } from "./Keys";
import { goToPart } from "./Part";

const PARTS = [["emails", "Email notifications"], ["alerts", "Desktop alerts"], ["desktop", "Desktop app"], ["addresses", "Email addresses"], ["keys", "API keys"]] as const;

/** What a person sets for themselves (#3433): their emails, the address these go to, their API keys, and the desktop app (#3720). */
export function YourSettingsPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  // A person from outside makes no keys (#2092).
  const { external } = usePortalAccess();
  const desktop = useBranding().data?.desktop?.enabled ?? false;
  const shown = { emails: true, alerts: desktop, desktop, addresses: true, keys: !external };
  const parts = PARTS.filter(([id]) => shown[id]);
  return (
    <div className="@container grid grid-cols-[minmax(0,1fr)] gap-4">
      <PageHeader title="Settings" subtitle="Changes are saved automatically." />
      <nav aria-label="On this page" className="flex flex-wrap gap-x-2 @5xl:hidden">
        {parts.map(([id, name]) => <Button key={id} type="button" variant="link" className="px-1.5" onClick={() => goToPart(id)}>{name}</Button>)}
      </nav>
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 @5xl:grid-cols-[minmax(0,2.2fr)_minmax(0,1fr)]">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          <Emails onNavigate={onNavigate} />
          {desktop && <Alerts />}
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          {desktop && <DesktopApp />}
          <Addresses />
          {!external && <Keys />}
        </div>
      </div>
    </div>
  );
}
