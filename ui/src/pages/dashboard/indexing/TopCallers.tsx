import { useTopCallers, type Caller } from "@/api/admin/hooks/indexing";
import { useNames } from "@/api/portal/hooks/names";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { formatShare } from "@/lib/chart";
import { formatUser } from "@/lib/formatUser";

const SERVICE = "service account: new calls are not recorded";

function note({ share, persona, service_account: marked, excluded_by_config: excluded }: Caller): string {
  return [formatShare(share, 1), persona || "no persona", (marked || excluded) && SERVICE].filter(Boolean).join(", ");
}

/** Whose calls fill the index. The persona is where recording them is turned off. */
export function TopCallers({ onNavigate }: { onNavigate: (path: string) => void }) {
  const { data, isPending, isError, refetch } = useTopCallers(true);
  const callers = data?.principals ?? [];
  const names = useNames(callers.flatMap((c) => (c.user_email ? [c.user_email] : [])));
  const rows = callers.map((c) => ({ key: `${c.user_id}/${c.persona}`, name: names[c.user_email?.toLowerCase() ?? ""] ?? formatUser(c.user_id, c.user_email), value: c.records, note: note(c), rest: !c.persona }));
  return (
    <Breakdown
      title="Top Callers"
      sub="Users with the most recorded calls. Every recorded call is indexed. To reduce the size of the index, turn off recording in the persona of a program with many calls."
      loading={isPending}
      failed={isError && !data}
      onRetry={() => void refetch()}
      first={5}
      whole={data?.total}
      rows={rows}
      none="No recorded calls."
      onOpen={(row) => onNavigate(`/admin/personas/${encodeURIComponent(callers.find((c) => `${c.user_id}/${c.persona}` === row.key)!.persona)}`)}
    />
  );
}
