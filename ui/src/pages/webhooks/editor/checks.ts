// What is wrong with a value of the source editor, as a sentence, or "".

const LONGEST = 63;

/** Capitals, spaces and underscores can only be meant one way. Done while it is typed. */
export const tidySourceName = (text: string): string => text.trimStart().toLowerCase().replace(/[\s_]+/g, "-");

export function wrongSourceName(name: string): string {
  if (name.length > LONGEST) return `The name can have up to ${LONGEST} characters.`;
  if (!/^[a-z]/.test(name)) return "The name has to start with a small letter, a to z.";
  if (!/^[a-z0-9-]+$/.test(name)) return "The name can have small letters, numbers and dashes.";
  return name === "new" ? "This name cannot be used. Choose another one." : "";
}

export const wrongHeader = (name: string): string => (/^[A-Za-z0-9!#$%&'*+.^_`|~-]+$/.test(name) ? "" : "A header has only letters, numbers and dashes, such as X-Signature.");
export const wrongUser = (user: string): string => (user.includes(":") ? "A user has no colon." : "");

const PART = /\{[^}]*\}/g;

/** A text with parts in braces that the portal fills in, such as v0:{timestamp}:{body}. */
export const wrongTemplate = (needs: string, known: readonly string[]) => (text: string): string => {
  const parts: string[] = text.match(PART) ?? [];
  const other = parts.find((p) => !known.includes(p));
  if (other) return `${other} is not known. Use ${known.join(", ")}.`;
  if (!parts.includes(needs)) return `It needs ${needs}.`;
  return new Set(parts).size < parts.length ? "Each part can be there once." : "";
};

const wrongParts = wrongTemplate("{signature}", ["{signature}", "{timestamp}"]);
export const wrongPattern = (text: string): string => wrongParts(text) || (text.includes("}{") ? "Put a character between the two parts." : "");
export const wrongSigned = wrongTemplate("{body}", ["{id}", "{timestamp}", "{body}"]);

const isBase64 = (text: string) => /^[A-Za-z0-9+/]+={0,2}$/.test(text) && text.length % 4 === 0;

/** The secret for the way that the sender proves itself. What was typed is not repeated. */
export function wrongSecret(secret: string, { mode, sender, base64 }: { mode: string; sender: string; base64: boolean }): string {
  if (mode === "path_token" && secret.includes("/")) return "This secret is a part of the address, so it cannot have a slash.";
  if ((mode === "ed25519" || sender === "discord") && !/^[0-9a-f]{64}$/i.test(secret.trim())) return "A public key has 64 characters, 0 to 9 and a to f.";
  return mode === "hmac" && base64 && !isBase64(secret.trim()) ? "This is not Base64. Under Signature you chose that the secret is Base64." : "";
}

/** What somebody pasted in place of a host: an address with its scheme, port or path. */
export const tidyHost = (text: string): string => text.trim().replace(/^[a-z]+:\/\//i, "").replace(/[/:?#].*$/, "").toLowerCase();
export const wrongMailHost = (host: string): string => (/^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$/i.test(host.trim()) ? "" : "This is no address of a server. It should look like imap.example.com.");
export const wrongAllowed = (text: string): string =>
  /^@[^\s@]+\.[^\s@]+$|^[^\s@<>,;]+@[^\s@<>,;]+\.[^\s@<>,;]+$/.test(text.trim()) ? "" : "It should be an address, such as invoices@example.com, or a domain, such as @example.com.";
