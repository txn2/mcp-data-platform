// What is wrong with a value of the source editor, as a sentence, or "".

const LONGEST = 63;

/** Capitals, spaces and underscores can only be meant one way. Done while it is typed. */
export const tidySourceName = (text: string): string => text.trimStart().toLowerCase().replace(/[\s_]+/g, "-");

export function wrongSourceName(name: string): string {
  if (name.length > LONGEST) return `The name can have up to ${LONGEST} characters.`;
  if (!/^[a-z]/.test(name)) return "The name must start with a lowercase letter (a to z).";
  if (!/^[a-z0-9-]+$/.test(name)) return "Use only lowercase letters, numbers and hyphens.";
  return name === "new" ? "This name cannot be used. Choose another name." : "";
}

export const wrongHeader = (name: string): string => (/^[A-Za-z0-9!#$%&'*+.^_`|~-]+$/.test(name) ? "" : "A header can contain only letters, numbers and hyphens, such as X-Signature.");
export const wrongUser = (user: string): string => (user.includes(":") ? "A username cannot contain a colon." : "");

const PART = /\{[^}]*\}/g;

/** A text with parts in braces that the portal fills in, such as v0:{timestamp}:{body}. */
export const wrongTemplate = (needs: string, known: readonly string[]) => (text: string): string => {
  const parts: string[] = text.match(PART) ?? [];
  const other = parts.find((p) => !known.includes(p));
  if (other) return `${other} is not supported. Use ${known.join(", ")}.`;
  if (!parts.includes(needs)) return `${needs} is required.`;
  return new Set(parts).size < parts.length ? "Use each part only once." : "";
};

const wrongParts = wrongTemplate("{signature}", ["{signature}", "{timestamp}"]);
export const wrongPattern = (text: string): string => wrongParts(text) || (text.includes("}{") ? "Enter a character between the two parts." : "");
export const wrongSigned = wrongTemplate("{body}", ["{id}", "{timestamp}", "{body}"]);

const isBase64 = (text: string) => /^[A-Za-z0-9+/]+={0,2}$/.test(text) && text.length % 4 === 0;

/** The secret for the way that the sender proves itself. What was typed is not repeated. */
export function wrongSecret(secret: string, { mode, sender, base64 }: { mode: string; sender: string; base64: boolean }): string {
  if (mode === "path_token" && secret.includes("/")) return "This secret is part of the URL, so it cannot contain a slash.";
  if ((mode === "ed25519" || sender === "discord") && !/^[0-9a-f]{64}$/i.test(secret.trim())) return "A public key has 64 characters: 0 to 9 and a to f.";
  return mode === "hmac" && base64 && !isBase64(secret.trim()) ? "This is not valid Base64. The signature settings say that the secret is Base64." : "";
}

/** What somebody pasted in place of a host: an address with its scheme, port or path. */
export const tidyHost = (text: string): string => text.trim().replace(/^[a-z]+:\/\//i, "").replace(/[/:?#].*$/, "").toLowerCase();
export const wrongMailHost = (host: string): string => (/^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$/i.test(host.trim()) ? "" : "Enter a valid server name, such as imap.example.com.");
export const wrongAllowed = (text: string): string =>
  /^@[^\s@]+\.[^\s@]+$|^[^\s@<>,;]+@[^\s@<>,;]+\.[^\s@<>,;]+$/.test(text.trim()) ? "" : "Enter an address, such as invoices@example.com, or a domain, such as @example.com.";
