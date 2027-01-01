import { useState } from "react";

import type { UserPage } from "@/api/admin/hooks/users";
import { useBranding } from "@/api/portal/hooks";
import { usePersonDevices, useRemovePersonDevice, type DesktopDevice } from "@/api/portal/hooks/desktop";
import { SectionCard } from "@/components/patterns/SectionCard";
import { RemoveDevice } from "@/components/RemoveDevice";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { deviceFacts } from "@/lib/desktopWords";
import { nameOf } from "@/lib/peopleWords";
import { Few, withCount } from "@/pages/connections/parts";

/** The computers on which a person is signed in to the desktop app (#3720), where it may be used. */
export function DevicesCard({ user }: { user: UserPage }) {
  const on = useBranding().data?.desktop?.enabled;
  return on ? <Devices user={user} /> : null;
}

function Devices({ user }: { user: UserPage }) {
  const { data, isPending, refetch } = usePersonDevices(user.email);
  const remove = useRemovePersonDevice(user.email);
  const [removing, setRemoving] = useState<DesktopDevice>();
  const devices = data?.devices ?? [];
  return (
    <SectionCard title={withCount("Desktop app", devices.length)}>
      {!data && (isPending ? <LoadingRows rows={2} /> : <NotLoaded small what="The computers" onRetry={() => void refetch()} />)}
      {data && devices.length === 0 && <p className="text-muted-foreground">Not signed in to Plexara Desktop on any computer.</p>}
      {devices.length > 0 && (
        <div className="grid gap-2">
          <p className="text-muted-foreground">Computers that are signed in to Plexara Desktop.</p>
          <Few items={devices} few={6} label="Computers with the desktop app" idOf={(d) => d.id}>
            {(d) => (
              <li className="flex items-start gap-2 border-b py-1.5 last:border-b-0">
                <div className="min-w-0 flex-1 wrap-anywhere">
                  <bdi className="font-medium">{d.name}</bdi>
                  {deviceFacts(d).map((fact) => <span key={fact} className="block text-muted-foreground">{fact}</span>)}
                </div>
                <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`Remove ${d.name}`} onClick={() => setRemoving(d)}>Remove</Button>
              </li>
            )}
          </Few>
        </div>
      )}
      {removing && (
        <RemoveDevice
          of={removing}
          effect={`${nameOf(user)} is signed out of Plexara Desktop on this computer within 15 minutes, and can sign in there again. To prevent that, block access for this user.`}
          onRemove={() => remove.mutateAsync(removing.id)}
          onClose={() => setRemoving(undefined)}
        />
      )}
    </SectionCard>
  );
}
