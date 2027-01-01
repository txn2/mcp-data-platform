import { useState } from "react";

import { useMyDevices, useRemoveMyDevice, type DesktopDevice } from "@/api/portal/hooks/desktop";
import { RemoveDevice } from "@/components/RemoveDevice";
import { Button } from "@/components/ui/button";
import { copyLink } from "@/lib/copyLink";
import { deviceFacts, SETUP_PAGE } from "@/lib/desktopWords";
import { sayNumber } from "@/lib/values";
import { goToPart, Part } from "./Part";

const PART = "desktop";
const FIRST = 6;

/** The computers on which the person is signed in to the desktop app, and how to add one (#3720). */
export function DesktopApp() {
  const query = useMyDevices();
  const remove = useRemoveMyDevice();
  const [removing, setRemoving] = useState<DesktopDevice>();
  const count = query.data?.devices.length ?? 0;
  return (
    <>
      <Part
        id={PART}
        title={<>Desktop app{count > 0 && <span className="ml-1.5 text-sm font-normal text-muted-foreground">{sayNumber(count)}</span>}</>}
        about={count > 0 ? "You are signed in to Plexara Desktop on these computers. If you lose one, remove it here." : undefined}
        query={query}
        rows={2}
      >
        {({ devices }) => (
          <>
            {devices.length > 0
              ? <List devices={devices} onRemove={setRemoving} />
              : <p>Plexara Desktop is an app for your computer. It keeps this portal open in its own window and alerts you when something new arrives. You are not signed in to it on any computer.</p>}
            <SetupPage none={devices.length === 0} />
          </>
        )}
      </Part>
      {removing && (
        <RemoveDevice
          of={removing}
          effect="You are signed out of Plexara Desktop on this computer within 15 minutes. You can sign in there again at any time."
          onRemove={() => remove.mutateAsync(removing.id)}
          onClose={() => setRemoving(undefined)}
          onDone={() => requestAnimationFrame(() => goToPart(PART))}
        />
      )}
    </>
  );
}

function List({ devices, onRemove }: { devices: DesktopDevice[]; onRemove: (d: DesktopDevice) => void }) {
  const [all, setAll] = useState(false);
  return (
    <div>
      <ul className="grid divide-y border-y">
        {(all ? devices : devices.slice(0, FIRST)).map((d) => (
          <li key={d.id} className="flex items-start justify-between gap-3 py-2.5">
            <div className="grid min-w-0 text-xs text-muted-foreground wrap-anywhere">
              <b className="text-sm text-foreground"><bdi>{d.name}</bdi></b>
              {deviceFacts(d).map((fact) => <span key={fact}>{fact}</span>)}
            </div>
            <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`Remove ${d.name}`} onClick={() => onRemove(d)}>Remove…</Button>
          </li>
        ))}
      </ul>
      {devices.length > FIRST && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayNumber(devices.length)}`}</Button>}
    </div>
  );
}

/** The page that sets the app up, for this computer or for another one. */
function SetupPage({ none }: { none: boolean }) {
  return (
    <div className="grid gap-2">
      <p className="text-muted-foreground">{none ? "The setup page has the download and the steps." : "To add a computer, open the setup page on it."}</p>
      <div className="flex flex-wrap gap-2">
        <Button asChild variant={none ? "default" : "outline"}><a href={SETUP_PAGE} target="_blank" rel="noopener">Open setup page</a></Button>
        <Button type="button" variant="outline" onClick={() => copyLink(SETUP_PAGE)}>Copy link</Button>
      </div>
    </div>
  );
}
