import type { Prompt } from "@/api/admin/types";

type Argument = Prompt["arguments"][number];

/** openingArguments is what an editor shows for a stored prompt: its own
 * arguments, then one for each placeholder in the text that has none (#3547). */
export function openingArguments(prompt: Pick<Prompt, "content"> & { arguments?: Argument[] | null }): Argument[] {
  const stored = prompt.arguments ?? [];
  const named = new Set(stored.map((a) => a.name));
  return [...stored, ...extractPromptArguments(prompt.content, stored).filter((a) => !named.has(a.name))];
}

/** argumentsToSave is the arguments a save sends: none when neither they nor
 * the text changed, so saving another field leaves the stored ones as they are. */
export function argumentsToSave<F extends { content: string; arguments: Argument[] }>(form: F, opened: F): Argument[] | undefined {
  const same = form.content === opened.content && JSON.stringify(form.arguments) === JSON.stringify(opened.arguments);
  return same ? undefined : form.arguments;
}

/** withContent is a prompt form after its text changed: a placeholder typed
 * adds an argument, one deleted takes its argument away, and what was written
 * about the others stays. */
export function withContent<F extends { content: string; arguments: Argument[] }>(form: F, content: string): F {
  return { ...form, content, arguments: extractPromptArguments(content, form.arguments) };
}

/** withArgument is a prompt form after one argument was described or its required mark changed. */
export function withArgument<F extends { arguments: Argument[] }>(form: F, name: string, patch: Partial<Argument>): F {
  return { ...form, arguments: form.arguments.map((a) => (a.name === name ? { ...a, ...patch } : a)) };
}

// extractPromptArguments scans prompt content for placeholders and returns a
// deduplicated, ordered argument list. Existing arguments matched by name
// keep their description and required flag; newly discovered placeholders
// default to required=true. Arguments no longer referenced in the content
// are dropped — content is the source of truth for the set.
//
// Recognized syntax (both forms are accepted to match the backend
// substituter in pkg/platform/prompts.go, which handles both via literal
// strings.ReplaceAll):
//
//   {{name}}     — preferred
//   {name}       — legacy
//
// `name` must start with a letter or underscore and may contain letters,
// digits, or underscores. Whitespace inside the braces is NOT tolerated
// because the backend substituter is a literal string replace ({{ name }}
// would survive substitution at runtime).
export function extractPromptArguments(
  content: string,
  existing: Prompt["arguments"] | undefined,
): Prompt["arguments"] {
  // One pass over the content, matching either form. `{{` is tried before
  // `{` so that "{{foo}}" is captured as a single double-brace placeholder
  // rather than as "{" + "{foo}" + "}".
  const re = /\{\{([a-zA-Z_][a-zA-Z0-9_]*)\}\}|\{([a-zA-Z_][a-zA-Z0-9_]*)\}/g;
  const seen = new Set<string>();
  const out: Prompt["arguments"] = [];
  const byName = new Map(existing?.map((a) => [a.name, a]) ?? []);
  let m: RegExpExecArray | null;
  while ((m = re.exec(content)) !== null) {
    const name = (m[1] ?? m[2])!;
    if (seen.has(name)) continue;
    seen.add(name);
    const prior = byName.get(name);
    out.push(prior ?? { name, description: "", required: true });
  }
  return out;
}
