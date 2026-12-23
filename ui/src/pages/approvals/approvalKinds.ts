import type { ApprovalKind } from "@/api/portal/hooks/approvals";

/**
 * APPROVAL_KINDS is the Type filter's choices, by name. The server's own list
 * is approval.Kinds, and TestEveryKindIsAChoiceInThePortal fails when one it
 * holds is not here (#3556).
 */
export const APPROVAL_KINDS: { value: ApprovalKind | ""; label: string }[] = [
  { value: "", label: "All types" },
  { value: "application", label: "Applications" },
  { value: "call", label: "Calls" },
  { value: "file", label: "File versions" },
  { value: "form", label: "Forms" },
  { value: "handler_version", label: "Handler versions" },
  { value: "plan", label: "Plans" },
  { value: "site", label: "Sites" },
];
