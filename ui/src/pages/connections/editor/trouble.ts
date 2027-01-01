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
  title: "The certificate of the server was rejected.",
  todo: "Check that the host matches the certificate. If the certificate was issued by a private authority, add the certificate of that authority under “Trusted certificates (CA)”.",
};
const TRINO_CERTIFICATE: Trouble = { title: CERTIFICATE.title, todo: "Compare the host with the name in the certificate. If the server uses a self-signed certificate, choose “TLS, no verification”." };
const NOT_ENCRYPTED: Trouble = { title: "The server does not support TLS on this port.", todo: "Check the port and the encryption." };
const NO_HOST: Trouble = { title: "Server not found.", todo: "Check the address for typing errors." };
const CLOSED: Trouble = { title: "The connection was refused on this port.", todo: "Check the port and whether the service is running." };
const SILENT: Trouble = { title: "The server did not respond.", todo: "Check the address and whether the platform can reach it. A firewall may block the connection." };
const WRONG_PLACE: Trouble = { title: "The server responded with 404 Not Found.", todo: "Check the path after the host. The full URL is in the documentation of the provider." };
const RIGHTS: Trouble = { title: "The sign-in was accepted, but permission is missing.", todo: "Give the user or the key read permission in the other system." };
const SIGN_IN: Trouble = { title: "The username, key or password was rejected.", todo: "Copy the value again from the other system. Check for spaces at the end and whether it has expired." };
const NO_DATABASE: Trouble = { title: "This database does not exist on the server.", todo: "Check the name of the database. It is case-sensitive." };
const NOT_SAID: Trouble = { title: "The connection failed.", todo: "Check the address and whether the platform can reach it." };

const AWS_KEY_ID: Trouble = { title: "AWS does not know this access key ID.", todo: "Copy the access key ID again, and check in AWS that the key is active." };
const AWS_SECRET: Trouble = { title: "The secret access key does not match the access key ID.", todo: "Enter both values of the same key. AWS shows a secret access key only once. If you do not have it, create a new access key." };
const AWS_REGION: Trouble = { title: "The region is wrong.", todo: "Under “Authentication”, choose the region of the service. The base URL has to name the same region." };
const AWS_SERVICE: Trouble = { title: "The service is wrong.", todo: "Under “Authentication”, choose the service that the base URL belongs to. The response names the one that AWS expects." };
const AWS_CLOCK: Trouble = { title: "The clock of the platform is wrong.", todo: "AWS accepts a request only for a few minutes after it is signed. Correct the time on the server of the platform. The keys can stay as they are." };

/** What AWS says of a signature it refuses, whose first words are the same for a wrong key and a wrong region. */
const AWS_SIGNS: [RegExp, Trouble][] = [
  [/signature expired|signature not yet current|RequestTimeTooSkewed|RequestExpired/i, AWS_CLOCK],
  [/scoped to a valid region|region '[^']*' is wrong|PermanentRedirect/i, AWS_REGION],
  [/scoped to (the )?correct service|service '[^']*' is wrong|incorrect service/i, AWS_SERVICE],
  [/InvalidAccessKeyId|InvalidClientTokenId|UnrecognizedClient|security token included in the request is invalid/i, AWS_KEY_ID],
  [/SignatureDoesNotMatch|InvalidSignature|request signature we calculated does not match/i, AWS_SECRET],
];

/** From the most certain sign to the least. */
const SIGNS: [RegExp, Trouble][] = [
  [/database "?[^"]*"? does not exist|3D000/i, NO_DATABASE],
  [/first record does not look like a TLS|server gave HTTP response to HTTPS|does not support SSL|SSL is not enabled/i, NOT_ENCRYPTED],
  [/x509|certificate|tls:/i, CERTIFICATE],
  [/no such host|name or service not known|server misbehaving|cannot resolve/i, NO_HOST],
  [/connection refused/i, CLOSED],
  [/timeout|timed out|deadline exceeded|unreachable|no route/i, SILENT],
  [/\b403\b|forbidden|permission denied|access ?denied|not authorized to/i, RIGHTS],
  [/\b401\b|unauthori[sz]ed|password authentication failed|invalid (token|credentials|access key)/i, SIGN_IN],
  [/\b404\b|not found/i, WRONG_PLACE],
];

const firstOf = (signs: [RegExp, Trouble][], said: string) => signs.find(([sign]) => sign.test(said))?.[1];

export function troubleOf(kind: ConnectionKind, answer: Pick<CheckAnswer, "state" | "error" | "detail">): Trouble {
  const said = `${answer.error ?? ""} ${answer.detail ?? ""}`;
  const aws = firstOf(AWS_SIGNS, said);
  if (aws) return aws;
  const found = firstOf(SIGNS, said);
  if (answer.state === "refused") return found === RIGHTS ? RIGHTS : SIGN_IN;
  if (found === CERTIFICATE && kind === "trino") return TRINO_CERTIFICATE;
  return found ?? NOT_SAID;
}
