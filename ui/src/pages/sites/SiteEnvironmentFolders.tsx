import { useState } from "react";
import type { Site, SiteEnvironment } from "@/api/portal/hooks/sites";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { useAuthStore } from "@/stores/auth";
import { FolderPick } from "./SiteMedia";
import type { OwnFolders } from "./siteFolders";

// The Folders and Shared caching settings of an environment.

// EnvironmentFolders is which folder the environment serves at each of the
// site's addresses (#2956): the site's, or one of its own.
export function EnvironmentFolders({ site, env, own, onOwn }: { site: Site; env: SiteEnvironment; own: OwnFolders; onOwn: (o: OwnFolders) => void }) {
  const userId = useAuthStore((s) => s.user?.user_id ?? "");
  const media = site.media ?? [];
  if (media.length === 0) return null;
  return (
    <fieldset className="space-y-2" data-testid="environment-folders">
      <legend className="text-sm font-medium">Folders</legend>
      <p className="text-xs text-muted-foreground">Promote and Roll back never change these.</p>
      {media.map((m) => {
        const mine = own[m.prefix];
        const set = (v: OwnFolders[string]) => onOwn({ ...own, [m.prefix]: v });
        return (
          <div key={m.prefix} className="space-y-2 rounded-md border p-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono text-sm">{m.prefix}</span>
              {(mine ? mine.pages : m.content) && <Badge variant="info">Pages</Badge>}
              {mine && <Badge variant="muted">Its own</Badge>}
            </div>
            <select
              className="h-9 w-full rounded-md border bg-background px-3 text-sm"
              aria-label={`Folder for ${m.prefix}`}
              value={mine ? "own" : "site"}
              onChange={(e) => set(e.target.value === "own" ? { scope: m.scope, scopeID: m.scope_id ?? "", folder: "", pages: m.content ?? false } : undefined)}
            >
              <option value="site">Site default: {m.folder}</option>
              <option value="own">Its own folder</option>
            </select>
            {mine && (
              <>
                <FolderPick id={`own${m.prefix.replace(/\//g, "-")}${env.name}`} value={mine} userId={userId} onChange={(v) => set({ ...mine, ...v })} />
                <Serves prefix={m.prefix} pages={mine.pages} onPages={(pages) => set({ ...mine, pages })} />
              </>
            )}
          </div>
        );
      })}
    </fieldset>
  );
}

const SERVES: [boolean, string, string][] = [
  [true, "Pages", "The site's templates turn each record into a page."],
  [false, "Files", "Each file is served as it is."],
];

// Serves is whether the records of a folder of the environment's own become
// pages (#3162).
function Serves({ prefix, pages, onPages }: { prefix: string; pages: boolean; onPages: (p: boolean) => void }) {
  return (
    <fieldset className="space-y-1.5" aria-label={`What ${prefix} serves`}>
      <legend className="text-sm font-medium">Serves</legend>
      {SERVES.map(([value, label, text]) => (
        <label key={label} className="flex items-start gap-2 text-sm">
          <input type="radio" name={`serves-${prefix}`} className="mt-1" checked={pages === value} onChange={() => onPages(value)} />
          <span>
            {label} <span className="text-xs text-muted-foreground">{text}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}

const KEEP_FOR = [5, 10, 30, 60];

/** A length of time in seconds, in words. */
function seconds(n: number): string {
  return n === 60 ? "1 minute" : `${n} seconds`;
}

// SharedCaching is whether a CDN or proxy may hold what the environment's
// public domains answer, and for how long (#2965).
export function SharedCaching({ value, onChange }: { value: number; onChange: (n: number) => void }) {
  const [last, setLast] = useState(value || 10);
  const choices = [...new Set([...KEEP_FOR, last])].sort((a, b) => a - b);
  const keep = (n: number) => {
    setLast(n);
    onChange(n);
  };
  return (
    <fieldset className="space-y-2" data-testid="shared-caching">
      <legend className="text-sm font-medium">Shared caching</legend>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={value > 0} onChange={(e) => onChange(e.target.checked ? last : 0)} />
        Let a CDN or proxy keep public pages
      </label>
      {value > 0 && (
        <>
          <label className="block space-y-1 text-sm">
            <span className="block font-medium">Keep for</span>
            <select className="h-9 w-48 rounded-md border bg-background px-3 text-sm" value={value} onChange={(e) => keep(Number(e.target.value))}>
              {choices.map((n) => (
                <option key={n} value={n}>
                  {seconds(n)}
                </option>
              ))}
            </select>
          </label>
          <Alert variant="warning">
            <AlertDescription>A promote, a content edit, or making a domain private can take up to {seconds(value)} to show.</AlertDescription>
          </Alert>
        </>
      )}
    </fieldset>
  );
}

// FoldersWaiting says a change of folders waits in Approvals.
export function FoldersWaiting({ env, prefixes, approval }: { env: string; prefixes: string[]; approval?: { id: string } }) {
  return (
    <div role="status" className="space-y-1 rounded-md border border-amber-300 bg-amber-50 p-2 text-sm dark:border-amber-800 dark:bg-amber-950">
      <p className="font-medium">
        Changing the folder behind {prefixes.join(" and ")} in {env} is waiting for approval
      </p>
      <p>None of these settings is saved yet. When it is approved, save them again.</p>
      {approval && (
        <a className="underline" href={`/portal/approvals/${encodeURIComponent(approval.id)}`}>
          Open the request
        </a>
      )}
    </div>
  );
}
