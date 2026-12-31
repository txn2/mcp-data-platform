import { BookOpen, Database, FileCode2, FileText, FolderOpen, LayoutGrid, Link2, MessageSquareText, Plug, Unlink } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { parseRef, refHref, type ResolvedRef, type RefType } from "@/lib/entityRefs";
import { Badge } from "@/components/ui/badge";
import { openHere } from "@/components/ui/list-name";
import { inApp, inBase } from "@/lib/inApp";

const TYPE_ICONS: Record<RefType, LucideIcon> = {
  asset: LayoutGrid,
  prompt: MessageSquareText,
  collection: FolderOpen,
  knowledge_page: BookOpen,
  connection: Plug,
  script: FileCode2,
  resource: FileText,
  catalog: Database,
  unknown: Link2,
};

const PLACES: [RegExp, RefType][] = [
  [/^\/(?:knowledge\/pages|projects\/[^/]+\/knowledge)\/[^/]/, "knowledge_page"],
  [/^\/assets\/[^/]/, "asset"],
  [/^\/resources\/[^/]/, "resource"],
  [/^\/collections\/[^/]/, "collection"],
  [/^\/prompts\/[^/]/, "prompt"],
];

/** The picture of what a plain address of this portal leads to. */
export function PlaceIcon({ href = "" }: { href?: string }) {
  const at = inApp(href);
  const kind = PLACES.find(([place]) => place.test(at))?.[1];
  const Icon = kind && TYPE_ICONS[kind];
  return Icon ? <Icon className={LINK_ICON} aria-hidden /> : null;
}

const LINK_ICON = "mr-1 inline size-3.5 align-[-2px]";

// What cannot be followed is a ui/badge sized for inline prose: square-cornered so it reads as a
// citation rather than a status pill, and out of the markdown renderer's typography.
const CHIP = "not-prose mx-0.5 rounded-md border align-baseline no-underline";

type ParsedRef = ReturnType<typeof parseRef>;

// chipIdentity is what a reference calls itself: the server's resolution when it
// has one, the author's words or the URN's own shape when it does not, and the raw
// URN as a last resort — a chip always says something.
function chipIdentity(urn: string, parsed: ParsedRef, resolved?: ResolvedRef, words?: string) {
  return {
    type: (resolved?.type ?? parsed?.type ?? "unknown") as RefType,
    label: resolved?.label ?? words ?? parsed?.fallbackLabel ?? urn,
  };
}

// chipFace adds where the reference goes, if anywhere: a destination only for a
// live reference with both a route and a navigator.
function chipFace(urn: string, hasNavigator: boolean, resolved?: ResolvedRef, words?: string) {
  const parsed = parseRef(urn);
  const broken = resolved != null && !resolved.exists;
  const href =
    broken || !parsed || !hasNavigator
      ? null
      : refHref(parsed.type, parsed.id, parsed.urn);
  // The address of an item known only by its id says nothing a reader can use,
  // and a name already stands for it (#3048); a connection's or a table's says
  // where it is.
  const address = parsed?.id ? undefined : urn;
  return { ...chipIdentity(urn, parsed, resolved, words), broken, href, address };
}

/**
 * EntityChip renders an entity reference (mcp:) as a type icon plus the
 * entity's display name. When the server has resolved the reference
 * it shows the real name; before resolution (or without a resolver) it falls back
 * to the name derived from the reference.
 *
 * It has three visual states so a chip never lies about being clickable (#709):
 * - A reference to a deleted entity (resolved.exists === false) renders as a
 *   broken-reference chip (struck through, broken-link icon) and is never a link.
 * - A live reference with an in-app route and an onNavigate handler deep-links to
 *   the target and looks like the other links of the text.
 * - A live reference with no destination (e.g. a connection ref, which has no
 *   in-portal view) renders as a neutral, non-link chip, so it is not
 *   styled to look clickable when it is not.
 */
export function EntityChip({
  urn,
  resolved,
  words,
  onNavigate,
}: {
  urn: string;
  resolved?: ResolvedRef;
  /** What the author of the link calls it, shown until the server names it. */
  words?: string;
  onNavigate?: (path: string) => void;
}) {
  const { type, label, broken, href, address } = chipFace(urn, onNavigate != null, resolved, words);
  const Icon = broken ? Unlink : (TYPE_ICONS[type] ?? Link2);

  // A live (non-broken) reference deep-links when it has a route and a navigator.
  // A catalog citation is navigable too: it opens the entity in the Catalog
  // section, so a catalog reference is a link everywhere a reference is rendered.
  if (href && onNavigate) {
    return (
      <a
        href={inBase(href)}
        title={address}
        className="font-medium text-link no-underline hover:underline"
        onClick={openHere(() => onNavigate(href))}
      >
        <Icon className={LINK_ICON} aria-hidden />
        {label}
      </a>
    );
  }

  // Non-link chips: broken refs are struck through and muted; a live ref with no
  // destination is neutral (normal text) but never in link styling, so it does
  // not look clickable when it is not.
  return (
    <Badge
      variant="muted"
      title={broken ? "No longer exists" : address}
      className={`${CHIP} border-border ${broken ? "line-through" : "text-foreground"}`}
    >
      <Icon className="size-3 shrink-0" aria-hidden />
      <span>{label}</span>
    </Badge>
  );
}
