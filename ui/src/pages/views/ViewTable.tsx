import type { Asset } from "@/api/portal/types";
import { ContentTypeBadge } from "@/components/ContentTypeBadge";
import { StatusPill } from "@/pages/library/StatusPill";
import { shortDate } from "./viewText";

/** A view's assets as rows (#2505): name, status, owner, type and when updated. */
export function ViewTable({ assets, onNavigate }: { assets: Asset[]; onNavigate: (path: string) => void }) {
  return (
    <div className="overflow-x-auto rounded-lg border">
      <table className="w-full text-sm">
        <thead className="bg-muted/50 text-left text-xs text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">Name</th>
            <th className="px-3 py-2 font-medium">Status</th>
            <th className="px-3 py-2 font-medium">Owner</th>
            <th className="px-3 py-2 font-medium">Type</th>
            <th className="px-3 py-2 font-medium">Updated</th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {assets.map((a) => (
            <tr key={a.id} className="hover:bg-accent/50">
              <td className="max-w-[18rem] px-3 py-2">
                <a
                  href={`/portal/assets/${a.id}`}
                  className="block truncate font-medium hover:underline"
                  onClick={(e) => {
                    e.preventDefault();
                    onNavigate(`/assets/${a.id}`);
                  }}
                >
                  {a.name}
                </a>
              </td>
              <td className="px-3 py-2">
                <StatusPill status={a.status?.value} />
              </td>
              <td className="px-3 py-2 text-muted-foreground">{a.owner_email}</td>
              <td className="px-3 py-2">
                <ContentTypeBadge contentType={a.content_type} />
              </td>
              <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">{shortDate(a.updated_at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
