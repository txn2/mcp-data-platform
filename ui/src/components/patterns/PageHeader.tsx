import { ArrowLeft, type LucideIcon } from "lucide-react";

// PageHeader is the one shape a detail view opens with: the way back, where the
// entity sits, what it is, and what the reader can do to it — in that order, in
// one place. Page-level actions live in its actions slot so they stop scattering
// down the page; section-scoped actions belong to their SectionCard instead.
export function PageHeader({
  backLabel,
  onBack,
  breadcrumb,
  icon: Icon,
  title,
  urn,
  subtitle,
  actions,
}: {
  backLabel?: string;
  onBack?: () => void;
  // The location trail (e.g. GlossaryBreadcrumb), rendered between the back
  // link and the title.
  breadcrumb?: React.ReactNode;
  icon?: LucideIcon;
  title: React.ReactNode;
  // The entity's identity line under the title, rendered monospace.
  urn?: string;
  // A plain descriptive line under the title (a category, a status).
  subtitle?: React.ReactNode;
  actions?: React.ReactNode;
}) {
  return (
    <div className="space-y-3">
      {onBack && (
        <button
          onClick={onBack}
          className="inline-flex items-center gap-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground"
        >
          <ArrowLeft className="size-4" /> {backLabel ?? "Back"}
        </button>
      )}
      {breadcrumb}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          {/* break-words so a long unbroken identifier (a registered table's
              catalog.schema.table, #1796) wraps inside the header instead of
              running under the actions beside it. */}
          <h2 className="flex items-center gap-2 text-lg font-semibold break-words">
            {Icon && <Icon className="size-4 shrink-0 text-muted-foreground" />}
            {/* Its own span: a flex row's text is a flex item that will not
                shrink below its longest word, so a name with no break point
                held the page open past a phone's width (#2463). */}
            <span className="min-w-0 [overflow-wrap:anywhere]">{title}</span>
          </h2>
          {urn && <p className="break-all font-mono text-xs text-muted-foreground">{urn}</p>}
          {subtitle && <p className="text-xs text-muted-foreground">{subtitle}</p>}
        </div>
        {/* The actions wrap rather than holding one row: at phone width the
            widest of these rows (a shared asset's Feedback, Shared badge,
            Download, Save to My Assets and the sidebar toggle) is wider than
            the screen, and a group that can neither shrink nor wrap pushed it
            off the right edge with no way to reach it but panning (#1693). */}
        {actions && <div data-testid="page-header-actions" className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
    </div>
  );
}
