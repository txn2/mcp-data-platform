import { useLastVersions, type SavedVersion } from "@/api/automations/versions";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { sayCount, sayWhen } from "@/lib/values";
import { usePeople } from "../../parts/useYou";
import { linkTo, toVersion } from "../../routes";
import { sayChange } from "../../versions/versionWords";
import type { One } from "../useOne";
import { inText } from "../../words";

/** Who changed it last, and what is different since. */
export function ChangedCard({ one: { id, base, go, open } }: { one: One }) {
  const { data, isError, refetch } = useLastVersions(id);
  const nameOf = usePeople(data?.items.map((v) => v.saved_by) ?? []);
  const line = (v: SavedVersion) => {
    const to = toVersion(id, v.version, base);
    return (
      <li key={v.version} className="border-t py-2 first:border-t-0 first:pt-0">
        <span className="wrap-anywhere">{sayChange(v)}</span>
        <span className="block text-xs text-muted-foreground">{sayWhen(new Date(v.saved_at))} by {inText(nameOf(v.saved_by))}, <ItemLink name={`version ${sayCount(v.version)}`} href={linkTo(to)} onOpen={() => go(to)} /></span>
      </li>
    );
  };
  return (
    <DocumentCard title="What changed">
      {isError && !data ? <NotLoaded small what="The last changes" onRetry={() => void refetch()} /> : !data ? <LoadingRows rows={3} /> : <ul>{data.items.map(line)}</ul>}
      <div><Button type="button" variant="link" className="px-0" onClick={() => open("versions")}>All versions</Button></div>
    </DocumentCard>
  );
}
