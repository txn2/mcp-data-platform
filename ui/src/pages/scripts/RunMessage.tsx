import type { RunPost, RunPostRecipient } from "@/api/portal/hooks/channels";
import { StatusBadge } from "@/components/cards/StatusBadge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

// EMAIL says what became of each person's email.
const EMAIL: Record<RunPostRecipient["email"], { text: string; variant: "success" | "error" | "neutral" }> = {
  sent: { text: "Emailed", variant: "success" },
  queued: { text: "Email queued", variant: "neutral" },
  daily: { text: "In daily digest", variant: "neutral" },
  failed: { text: "Email failed", variant: "error" },
  off: { text: "Email off", variant: "neutral" },
};

const ACCESS: Record<NonNullable<RunPostRecipient["access"]>, string> = {
  held: "Already had access",
  given: "Given access to view",
};

/**
 * RunMessage is one message a run sent to people by name (#3044): who it
 * reached, how, the report it published, and who it did not reach and why.
 */
export function RunMessage({ post, onNavigate }: { post: RunPost; onNavigate: (path: string) => void }) {
  const people = post.recipients ?? [];
  const assetId = post.asset_id;
  return (
    <div className="space-y-2 rounded-md border p-3 text-xs" data-testid="run-message">
      <p className="font-medium">
        Sent to {people.length} {people.length === 1 ? "person" : "people"}
      </p>
      {assetId ? (
        <p>
          <button
            type="button"
            className="text-primary hover:underline"
            onClick={() => onNavigate(`/assets/${encodeURIComponent(assetId)}`)}
          >
            {post.title}
          </button>{" "}
          <span className="text-muted-foreground">
            published{post.asset_version ? `, version ${post.asset_version}` : ""}
          </span>
        </p>
      ) : (
        <p>{post.title}</p>
      )}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Person</TableHead>
            <TableHead>Inbox</TableHead>
            <TableHead>Email</TableHead>
            {assetId && <TableHead>Access</TableHead>}
          </TableRow>
        </TableHeader>
        <TableBody>
          {people.map((r) => (
            <TableRow key={r.person}>
              <TableCell>{r.person}</TableCell>
              <TableCell>In Inbox</TableCell>
              <TableCell className="whitespace-normal">
                <StatusBadge variant={EMAIL[r.email].variant}>{EMAIL[r.email].text}</StatusBadge>
                {r.error && <span className="ml-2 text-destructive">{r.error}</span>}
              </TableCell>
              {assetId && <TableCell className="text-muted-foreground">{r.access ? ACCESS[r.access] : ""}</TableCell>}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {(post.not_sent ?? []).map((n) => (
        <p key={n.person} className="text-muted-foreground" data-testid="run-message-not-sent">
          Not sent to {n.person}: {n.reason}.
        </p>
      ))}
    </div>
  );
}
