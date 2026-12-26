import { DEV, environmentAfter, environmentOf, PROD, type Site, type SiteFacts } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { useSiteDialog } from "../frame/dialogs";

/** How far the next environment is behind dev, with the way to bring it there. */
export function PromoteBar({ site, facts }: { site: Site; facts?: SiteFacts }) {
  const open = useSiteDialog();
  const dev = environmentOf(site, DEV);
  const next = environmentAfter(site, DEV);
  const files = facts?.environments.find((e) => e.name === next?.name)?.behind?.files;
  if (!dev || !next?.release || !files) return null;
  return (
    <Note tone="info" className="md:items-center"><div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <p className="min-w-40 flex-1">{plural(files, "file is", "files are")} different in {next.name}. {next.name === PROD ? "Visitors will see your changes after you promote dev." : "Visitors will see your changes when the release is in prod."}</p>
      <Button type="button" variant="outline" onClick={() => open({ kind: "promote", environment: next.name })}>Promote release {sayCount(dev.release)} to {next.name}…</Button>
    </div></Note>
  );
}
