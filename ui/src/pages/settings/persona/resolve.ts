import { matcher } from "@/lib/rulePattern";

// Pure allow/deny resolution logic for the persona editor's live preview.
// Extracted from PersonaEditor.tsx (#766) so the wildcard matcher and the
// deny-by-default decision engine can be unit-tested (and re-used by the
// rule/trace facets) without importing the React component tree.

// ---------------------------------------------------------------------------
// Pattern matching mirrors backend semantics in pkg/persona/filter.go:
//   1. Deny rules checked first  → match means DENIED
//   2. Allow rules checked second → match means ALLOWED
//   3. No match → DENIED (default)
// ---------------------------------------------------------------------------

/** Whether a rule's pattern covers a name, read as the server reads it. */
export function matchPattern(pattern: string, name: string): boolean {
  return pattern !== "" && matcher(pattern)(name);
}

export type Decision = "allow" | "deny" | "default-deny";

export interface TraceStep {
  bucket: "deny" | "allow";
  pattern: string;
  matched: boolean;
  decisive: boolean;
}

export interface Resolution {
  decision: Decision;
  matchedPattern: string;
  steps: TraceStep[];
}

// resolve mirrors pkg/persona/filter.go: both tools (evaluateToolAccess) and
// connections (IsConnectionAllowed) are deny-by-default. Deny patterns take
// precedence; otherwise an explicit allow match is required, and anything
// unmatched falls through to default-deny. There is no "empty allow means
// allow all" shortcut on either axis.
export function resolve(
  name: string,
  allow: string[],
  deny: string[],
): Resolution {
  const steps: TraceStep[] = [];
  let decision: Decision = "default-deny";
  let matchedPattern = "";
  let decisiveIdx = -1;

  for (const p of deny) {
    const matched = matchPattern(p, name);
    steps.push({ bucket: "deny", pattern: p, matched, decisive: false });
    if (matched && decisiveIdx === -1) {
      decision = "deny";
      matchedPattern = p;
      decisiveIdx = steps.length - 1;
    }
  }

  for (const p of allow) {
    const matched = matchPattern(p, name);
    steps.push({ bucket: "allow", pattern: p, matched, decisive: false });
    if (matched && decisiveIdx === -1) {
      decision = "allow";
      matchedPattern = p;
      decisiveIdx = steps.length - 1;
    }
  }

  if (decisiveIdx >= 0) steps[decisiveIdx]!.decisive = true;

  return { decision, matchedPattern, steps };
}
