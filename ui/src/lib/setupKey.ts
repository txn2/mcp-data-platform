// The setup key of an authenticator app: as letters, or in the address that its
// QR code holds. The rules of internal/totp, before the server is asked. No
// message repeats what was typed.

export interface SetupKey {
  /** "totp", or what else the address is for. */
  type: string;
  key: string;
  algorithm: string;
  digits: number;
  seconds: number;
}

const ADDRESS = /^otpauth:\/\/([^/?]*)[^?]*\??(.*)$/i;

export function readSetupKey(typed: string): SetupKey {
  const text = typed.trim();
  if (!/^otpauth:/i.test(text)) return { type: "totp", key: text, algorithm: "SHA1", digits: 6, seconds: 30 };
  const [, type = "", query = ""] = ADDRESS.exec(text) ?? [];
  const has = new URLSearchParams(query);
  return {
    type: type.toLowerCase(),
    key: has.get("secret") ?? "",
    algorithm: (has.get("algorithm") ?? "SHA1").toUpperCase(),
    digits: Number(has.get("digits") ?? 6),
    seconds: Number(has.get("period") ?? 30),
  };
}

const letters = (k: SetupKey) => k.key.replace(/[\s=-]/g, "");

const RULES: [(k: SetupKey) => boolean, string][] = [
  [(k) => k.type === "hotp", "These codes count up instead of changing with the time. That kind cannot be used here."],
  [(k) => k.type !== "totp", "This is not the address of a setup for codes. It begins with otpauth://totp/."],
  [(k) => letters(k) === "", "This address has no setup key in it."],
  [(k) => !/^[a-z2-7]+$/i.test(letters(k)), "A setup key has only the letters A to Z and the numbers 2 to 7."],
  [(k) => letters(k).length < 16, "This setup key is too short. Copy all of it."],
  [(k) => ![6, 8].includes(k.digits), "The codes must have 6 or 8 digits."],
  [(k) => !(k.seconds >= 1 && k.seconds <= 300), "The time for a code must be 1 to 300 seconds."],
  [(k) => !/^SHA(1|256|512)$/.test(k.algorithm), "Codes made in this way cannot be used here. The address has to say SHA1, SHA256 or SHA512."],
];

/** What is wrong with a setup key, or "". */
export const wrongSetupKey = (typed: string): string => RULES.find(([broken]) => broken(readSetupKey(typed)))?.[1] ?? "";

/** "6 digits, a new one every 30 seconds" */
export const sayCodes = ({ algorithm, digits, seconds }: Pick<SetupKey, "algorithm" | "digits" | "seconds">): string =>
  `${digits} digits, a new one every ${seconds} seconds${algorithm === "SHA1" ? "" : `, made with ${algorithm}`}`;
