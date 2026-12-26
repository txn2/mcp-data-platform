import type { PageRef } from "@/api/portal/hooks/pages";

// The links of a page's text to other things in the portal.

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** The text without the links to a thing. What they were written as stays. */
export function withoutLink(body: string, { urn, label }: Pick<PageRef, "urn" | "label">): string {
  const ref = escaped(urn);
  return body.replace(new RegExp(`\\[([^\\]]*)\\]\\(<?${ref}>?\\)`, "g"), "$1").split(urn).join(label);
}
