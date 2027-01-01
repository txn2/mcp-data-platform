import { Download, ExternalLink, FolderPlus, Link, PackageCheck, Pencil, TextCursorInput, Trash2 } from "lucide-react";

import { useEnvironmentFacts } from "@/api/applications/environments";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { pageOf } from "../words";
import { firstOf, lastOf, mayMove, waitingOf, type AppPage } from "./asks";

/** Why nothing can be released now, or "". The owner cannot change the tables of another environment. */
function whyNotRelease({ detail, admin }: AppPage, shares: string[]): string {
  if (!admin && shares.length > 0) return `${firstOf(detail).name} shares its tables with ${shares.join(" and ")}. An administrator can create separate tables.`;
  if ((detail.findings ?? []).some((f) => f.blocks)) return "Fix the problems that block the release first.";
  if (detail.parts.length === 0) return "It has no parts yet. Add parts first.";
  return waitingOf(detail) === 0 && firstOf(detail).release > 0 && !(detail.site_parts ?? []).some((s) => s.step !== s.serves) ? "Nothing has changed since the last release." : "";
}

function ReleaseButton(page: AppPage) {
  const { data = [] } = useEnvironmentFacts(page.id);
  const why = whyNotRelease(page, data.find((e) => e.name === firstOf(page.detail).name)?.shares_with ?? []);
  return <Button type="button" variant={why ? "outline" : "default"} reason={why || undefined} onClick={() => page.ask({ is: "release" })}><PackageCheck aria-hidden />Release…</Button>;
}

/** The address of the environment people use. */
function OpenButton({ id, detail }: AppPage) {
  const { data = [] } = useEnvironmentFacts(id);
  const address = data.find((e) => e.name === lastOf(detail).name)?.addresses?.[0];
  if (!address) return null;
  return <Button asChild variant="outline"><a href={address} target="_blank" rel="noreferrer"><ExternalLink aria-hidden />Open<span className="sr-only"> the application in a new tab</span></a></Button>;
}

export function HeaderActions(page: AppPage) {
  const { detail: { application: a }, id, admin, mayEdit, ask } = page;
  return (
    <>
      {mayMove(page, firstOf(page.detail).name) && <ReleaseButton {...page} />}
      <OpenButton {...page} />
      <ActionMenu
        label="More actions for this application"
        groups={[
          mayEdit ? [
            { id: "edit", label: admin ? "Edit description and owner…" : "Edit description…", icon: Pencil, onSelect: () => ask({ is: "edit" }) },
            { id: "rename", label: "Rename…", icon: TextCursorInput, onSelect: () => ask({ is: "rename" }) },
          ] : [],
          [
            { id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => ask({ is: "project" }) },
            { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(pageOf(id))) },
          ],
          admin ? [{
            id: "export", label: a.current_release ? `Export release ${a.current_release}…` : "Export…", icon: Download, hint: "A file for another portal, without secrets",
            reason: a.current_release ? undefined : "Create a release first.", onSelect: () => ask({ is: "export", release: a.current_release }),
          }] : [],
        ]}
        destructive={mayEdit ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => ask({ is: "delete" }) }] : undefined}
      />
    </>
  );
}
