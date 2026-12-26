import { KeyRound } from "lucide-react";

import type { Secret, SecretInput } from "@/api/admin/types";
import type { PickSource } from "@/lib/picker";

// The secret key of an account at Turnstile or hCaptcha is a stored secret that
// may be sent for bot checks and that no persona can use (#2388). It goes to
// the store of secrets alone, which never gives it back.

/** What such a secret lists among the places it may be sent to. */
const USE = "bot_check";

export const secretInput = (check: string, key: string): SecretInput => ({ description: `Secret key for the bot check ${check}`, kind: "value", value: key, allow_connections: [USE], allow_personas: [] });

const fits = (s: Secret) => (s.kind ?? "value") === "value" && s.allow_connections.includes(USE) && s.allow_personas.length === 0;

/** The stored secrets that a bot check can use. */
export const secretsSource = ({ data, isError, refetch }: { data?: { secrets: Secret[] }; isError: boolean; refetch: () => unknown }): PickSource => ({
  word: ["secret", "secrets"],
  placeholder: "Search secrets",
  hint: "Lists only secrets that are stored for bot checks and not limited to a persona.",
  loading: !data && !isError,
  failed: isError,
  onRetry: () => void refetch(),
  items: data?.secrets.filter(fits).map((s) => ({ id: s.name, name: s.name, detail: s.description || "For bot checks", icon: KeyRound })),
});
