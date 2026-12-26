import type { WebhookHandshake } from "@/api/admin/types";

// The senders that the portal knows by name (internal/webhook/whsource/presets.go):
// what each calls its secret, who makes it, and what its page asks for.

export interface Sender {
  name: string;
  /** What the sender's own page calls the secret. */
  secret: string;
  /** Who makes the secret: the person who sets this up, or the sender. */
  madeBy: "you" | "sender";
  /** It tests the address as soon as somebody enters it. */
  tests?: boolean;
  /** A chat, which gets no answer from a source. */
  chat?: boolean;
  /** Custom its page asks for. */
  more?: string;
  /** The headers it proves itself with. */
  headers?: string[];
  /** The headers are its own, so a request that has the first one comes from it. */
  own?: boolean;
  /** The field of the body its secret is in. */
  field?: string;
  /** It says when it sent a request, and an old one is refused. */
  aged?: boolean;
}

export const SENDERS: Record<string, Sender> = {
  github: { name: "GitHub", secret: "Webhook secret", madeBy: "you", more: "Choose JSON as the content type.", headers: ["X-Hub-Signature-256"], own: true },
  stripe: { name: "Stripe", secret: "Signing secret", madeBy: "sender", headers: ["Stripe-Signature"], own: true, aged: true },
  shopify: { name: "Shopify", secret: "Client secret", madeBy: "sender", headers: ["X-Shopify-Hmac-SHA256"], own: true },
  slack: { name: "Slack", secret: "Signing secret", madeBy: "sender", tests: true, chat: true, headers: ["X-Slack-Signature", "X-Slack-Request-Timestamp"], own: true, aged: true },
  zoom: { name: "Zoom", secret: "Secret token", madeBy: "sender", tests: true, headers: ["x-zm-signature", "x-zm-request-timestamp"], own: true, aged: true },
  teams: { name: "Microsoft Teams", secret: "Security token", madeBy: "sender", chat: true, headers: ["Authorization"] },
  microsoft_graph: { name: "Microsoft Graph", secret: "Client state", madeBy: "you", tests: true, field: "value[0].clientState" },
  discord: { name: "Discord", secret: "Application public key", madeBy: "sender", tests: true, chat: true, headers: ["X-Signature-Ed25519", "X-Signature-Timestamp"], own: true, aged: true },
  mattermost: { name: "Mattermost", secret: "Outgoing webhook token", madeBy: "sender", chat: true, field: "token" },
  jira: { name: "Jira Cloud", secret: "Secret", madeBy: "you", headers: ["X-Hub-Signature"] },
  gitlab: { name: "GitLab", secret: "Signing token", madeBy: "sender", headers: ["webhook-signature", "webhook-timestamp", "webhook-id"], aged: true },
  linear: { name: "Linear", secret: "Signing secret", madeBy: "sender", headers: ["Linear-Signature"], own: true, aged: true },
  monday: { name: "monday.com", secret: "Signing secret", madeBy: "sender", tests: true, more: "Create the webhook with the token of an app.", headers: ["Authorization"] },
  standard_webhooks: { name: "Any sender that follows Standard Webhooks", secret: "Signing secret", madeBy: "sender", headers: ["webhook-signature", "webhook-timestamp", "webhook-id"], aged: true },
  platform: { name: "Another portal of this platform", secret: "Signing secret", madeBy: "you", headers: ["X-Signature", "X-Timestamp"], aged: true },
};

export const isSender = (preset: string | undefined): preset is string => preset !== undefined && preset in SENDERS;

/** How a sender tests the address, for a choice and for a sentence. */
export const TESTS: Record<WebhookHandshake, { choice: string; answered: string }> = {
  none: { choice: "No verification", answered: "No verification" },
  challenge_echo: { choice: "Sends a value and expects it back (challenge)", answered: "The portal returns the value (challenge)" },
  cloudevents: { choice: "OPTIONS request (CloudEvents)", answered: "Verified as defined by CloudEvents" },
  zoom: { choice: "Zoom verification", answered: "Verified as defined by Zoom" },
  discord: { choice: "Discord verification", answered: "Verified as defined by Discord" },
  graph_validation: { choice: "Microsoft Graph verification", answered: "Verified as defined by Microsoft Graph" },
};

const METHODS: Record<string, string> = { sha1: "SHA-1", sha256: "SHA-256", sha512: "SHA-512" };
export const methodName = (algorithm = "sha256"): string => METHODS[algorithm] ?? algorithm;

/** Signed content, in words. Custom format is shown as it is written. */
export const SIGNED: Record<string, string> = { body: "Body", "timestamp.body": "Timestamp, dot, body", "id.timestamp.body": "ID, dot, timestamp, dot, body" };
