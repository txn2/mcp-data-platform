import type { AccessSource, Account, OwnPersona } from "@/api/portal/hooks/account";

const FROM: Record<Exclude<AccessSource, "default">, string> = {
  identity_provider: "the sign-in of your organization",
  assigned: "an administrator",
  api_key: "the roles of the key that you are signed in with",
};

const and = (parts: string[]) => (parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`);

/** Where the personas come from, in a sentence. One that everybody has says so itself. */
export function whereFrom({ personas }: { personas: Pick<OwnPersona, "sources">[] }): string {
  const own = personas.map((p) => p.sources.flatMap((s) => (s === "default" ? [] : [FROM[s]]))).filter((from) => from.length > 0);
  const [first, second, ...more] = [...new Set(own.flat())].map((from) => `from ${from}`);
  if (!first) return "";
  if (own.every((from) => from.length === 1 + more.length + (second ? 1 : 0))) return `${own.length === 1 ? "It comes" : "They come"} ${and([first, ...(second ? [second] : []), ...more])}.`;
  const several = own.some((from) => from.length > 1);
  if (several) return `They come ${and([first, second!, ...more])}, some of them from more than one.`;
  return `Some come ${first}, others ${and([second!, ...more])}.`;
}

/** Everybody has it, and nobody gave it. */
export const isEverybodys = ({ sources }: Pick<OwnPersona, "sources">) => sources.every((s) => s === "default");

export const SIGNED_IN: Record<Account["signed_in_with"], string> = {
  account: "with the sign-in of your organization",
  api_key: "with an API key",
  unknown: "Not known",
};
