import type { NewerVersion } from "@/api/changes";
import { useVersion } from "@/api/automations/versions";
import { useName } from "@/api/portal/hooks/names";
import { CompareCode } from "@/components/ui/compare";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";

// Somebody saved a version while its forerunner was on the screen, so nothing
// was approved or changed (#3584). What is new is shown, and it is decided again.

/** Said until the newer version is decided on. */
export const sayNewer = ({ version, latest_version: latest }: NewerVersion): string =>
  `Nothing was changed. There is a version ${sayCount(latest)} now, but you opened version ${sayCount(version)}. Review what is new first.`;

const useChanged = (id: string, newer: NewerVersion | null) => useVersion(id, newer?.latest_version, newer?.version);

/** Whether the reader can see yet what they decide on. */
export const useIsShown = (id: string, newer: NewerVersion | null): boolean => useChanged(id, newer).data !== undefined || newer === null;

/** Who saved the newer version, and what it changed in the code. */
export function SavedSince({ id, newer }: { id: string; newer: NewerVersion }) {
  const { version, latest_version: latest, changed_by: by, changed_at: at } = newer;
  const name = useName(by) ?? by ?? "Someone";
  const { data, isError, refetch } = useChanged(id, newer);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <p><bdi>{name}</bdi> saved version {sayCount(latest)} {at ? <When at={at} /> : "a moment ago"}, after the version {sayCount(version)} that you read.</p>
      {isError && <NotLoaded small what="What it changed" onRetry={() => void refetch()} />}
      {!data && !isError && <LoadingRows rows={4} />}
      {data && <CompareCode title={`What version ${sayCount(latest)} changed`} before={data.with?.source ?? ""} after={data.source} none={`The code is the same as in version ${sayCount(version)}.`} />}
    </div>
  );
}
