import { Code, File, FileText, Image, Table2, type LucideIcon } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

/**
 * The content families the portal distinguishes when it shows what an asset is.
 * A family, not a media type: `text/csv` and `application/csv` are one thing to
 * a reader, and both get the same icon.
 */
type Family = "tabular" | "component" | "markup" | "image" | "text" | "other";

const FAMILY_ICON: Record<Family, LucideIcon> = {
  tabular: Table2,
  component: Code,
  markup: Code,
  image: Image,
  text: FileText,
  other: File,
};

/** Substrings of the media types that hold a table: CSV, Parquet, an Excel workbook. */
const TABULAR_MARKERS = ["csv", "parquet", "spreadsheetml"];

function contentTypeFamily(contentType: string): Family {
  const lower = contentType.toLowerCase();
  if (TABULAR_MARKERS.some((marker) => lower.includes(marker))) return "tabular";
  if (lower.includes("jsx") || lower.includes("react")) return "component";
  if (lower.includes("html")) return "markup";
  if (lower.includes("svg") || lower.includes("image")) return "image";
  if (lower.includes("markdown") || lower.includes("text")) return "text";
  return "other";
}

/** The icon standing for a content type wherever an asset is listed. */
export function contentTypeIcon(contentType: string): LucideIcon {
  return FAMILY_ICON[contentTypeFamily(contentType)];
}

/**
 * ContentTypeBadge names what an asset is, by its media type. It is a kind and
 * not a state, so it has no color or shape of a status.
 */
export function ContentTypeBadge({
  contentType,
  className,
}: {
  contentType: string;
  className?: string;
}) {
  return (
    <Badge
      variant="secondary"
      className={cn("px-1.5", className)}
    >
      {contentType}
    </Badge>
  );
}
