import type { ProjectRef } from "@/api/portal/hooks/projects";

// ProjectTags is the projects a row is in (#2990): up to two names, then
// "+n", each opening its project. The server names only projects the reader
// is on.
export function ProjectTags({ refs, onNavigate }: { refs: ProjectRef[] | undefined; onNavigate: (path: string) => void }) {
  if (!refs || refs.length === 0) return null;
  const shown = refs.slice(0, 2);
  const more = refs.length - shown.length;
  return (
    <span className="inline-flex flex-wrap items-center gap-1 align-middle">
      {shown.map((r) => (
        <button
          key={r.id}
          type="button"
          className="rounded-full border px-1.5 text-[11px] leading-5 text-muted-foreground hover:text-foreground"
          onClick={(e) => {
            e.stopPropagation();
            onNavigate(`/projects/${encodeURIComponent(r.id!)}`);
          }}
        >
          {r.name}
        </button>
      ))}
      {more > 0 && (
        <span className="text-[11px] text-muted-foreground" title={refs.slice(2).map((r) => r.name).join(", ")}>
          +{more}
        </span>
      )}
    </span>
  );
}
