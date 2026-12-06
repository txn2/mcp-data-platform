import { MyAPIKeys } from "./MyAPIKeys";
import { NotificationPrefsCard } from "./NotificationPrefsCard";
import { YourAddressesCard } from "./YourAddressesCard";
import { usePortalAccess } from "@/hooks/usePortalAccess";

interface Props {
  // onNavigate routes an admin to the mail server settings from the
  // no-delivery notice. Absent for callers that render the page standalone.
  onNavigate?: (path: string) => void;
}

// ---------------------------------------------------------------------------
// UserSettingsPage: per-user settings (/settings): which kinds of
// notification are also emailed (everything reaches the Inbox, #2906), the
// person's addresses, and the keys they issue for themselves (#1759).
// ---------------------------------------------------------------------------

export function UserSettingsPage({ onNavigate }: Props) {
  // An external account issues no keys (#2092).
  const { external } = usePortalAccess();
  return (
    <div className="space-y-4">
      <NotificationPrefsCard onNavigate={onNavigate} />
      <YourAddressesCard />
      {!external && <MyAPIKeys />}
    </div>
  );
}
