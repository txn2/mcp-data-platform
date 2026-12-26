import type { CheckAnswer } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";

// What is wrong when a check fails: the address, the certificate, the sign-in or
// the rights. The words of the other system stand below, as it said them.

export interface Trouble {
  title: string;
  /** What to do. */
  todo: string;
}

const CERTIFICATE: Trouble = {
  title: "Its certificate was not accepted.",
  todo: "The address may be written another way than in the certificate, or a private authority made it. Then add the certificate of that authority under “Certificates to trust”.",
};
const TRINO_CERTIFICATE: Trouble = { title: CERTIFICATE.title, todo: "Compare the host with the name in the certificate. For a server with a certificate of its own, choose “Encrypted, without checking the certificate”." };
const NOT_ENCRYPTED: Trouble = { title: "It does not speak encrypted here.", todo: "The port may be the one without encryption. Look at the port and at the encryption." };
const NO_HOST: Trouble = { title: "There is no server with this address.", todo: "Look for a typing mistake in the address." };
const CLOSED: Trouble = { title: "The server is there, but nothing answers at this port.", todo: "Check the port, and whether the service runs." };
const SILENT: Trouble = { title: "It does not answer.", todo: "Check the address, and whether this platform may reach it. A firewall may have to let it through." };
const WRONG_PLACE: Trouble = { title: "The server answers, but there is nothing at this address.", todo: "Check the part after the host. The page of the vendor for developers has the whole address." };
const RIGHTS: Trouble = { title: "It accepts the sign-in, but does not allow this.", todo: "Give the user or the key the right to read at the other system." };
const SIGN_IN: Trouble = { title: "It answers, but refuses the user, key or password.", todo: "Copy it again from the other system. Look for a space at the end, and whether it has expired." };
const NO_DATABASE: Trouble = { title: "The server answers, but has no database of this name.", todo: "Check the name of the database. Capitals count." };
const NOT_SAID: Trouble = { title: "It did not work.", todo: "Check the address, and whether this platform may reach it." };

/** From the most certain sign to the least. */
const SIGNS: [RegExp, Trouble][] = [
  [/database "?[^"]*"? does not exist|3D000/i, NO_DATABASE],
  [/first record does not look like a TLS|server gave HTTP response to HTTPS|does not support SSL|SSL is not enabled/i, NOT_ENCRYPTED],
  [/x509|certificate|tls:/i, CERTIFICATE],
  [/no such host|name or service not known|server misbehaving|cannot resolve/i, NO_HOST],
  [/connection refused/i, CLOSED],
  [/timeout|timed out|deadline exceeded|unreachable|no route/i, SILENT],
  [/\b403\b|forbidden|permission denied|access ?denied|not authorized to/i, RIGHTS],
  [/\b401\b|unauthori[sz]ed|password authentication failed|invalid (token|credentials|access key)|SignatureDoesNotMatch|InvalidAccessKeyId/i, SIGN_IN],
  [/\b404\b|not found/i, WRONG_PLACE],
];

export function troubleOf(kind: ConnectionKind, answer: Pick<CheckAnswer, "state" | "error" | "detail">): Trouble {
  const said = `${answer.error ?? ""} ${answer.detail ?? ""}`;
  const found = SIGNS.find(([sign]) => sign.test(said))?.[1];
  if (answer.state === "refused") return found === RIGHTS ? RIGHTS : SIGN_IN;
  if (found === CERTIFICATE && kind === "trino") return TRINO_CERTIFICATE;
  return found ?? NOT_SAID;
}
