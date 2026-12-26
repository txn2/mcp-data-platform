import { CompareText } from "@/components/ui/compare";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { useText } from "./useText";

interface Props {
  textKey: readonly unknown[];
  url: string;
  name: string;
  by: string;
  mine: string;
  onClose: () => void;
}

/** What somebody saved meanwhile beside what was written here. */
export function VersionCompareText({ textKey, url, name, by, mine, onClose }: Props) {
  const theirs = useText([...textKey, "theirs"], url);
  return (
    <Sheet open wide title="See what changed" about={name} onClose={onClose} footer={<Button type="button" onClick={onClose}>Back to my text</Button>}>
      {theirs.isError && <NotLoaded small what="The newer version" onRetry={() => void theirs.refetch()} />}
      {theirs.isPending && <Loading label="Opening the newer version" />}
      {theirs.data !== undefined && <><p>From the version by {by} to yours. What you save replaces it.</p><CompareText label="What is different" before={theirs.data} after={mine} /></>}
    </Sheet>
  );
}
