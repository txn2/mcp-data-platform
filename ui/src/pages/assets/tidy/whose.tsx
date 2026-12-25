import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/AssetsFrame";

const KEY = "everyone";

/** Whether an administrator looks at everybody's things. It stands in the address. */
export function useEveryone(currentPath: string, onNavigate: Navigate) {
  const admin = useAuthStore((s) => s.isAdmin());
  const [, route = "", search = ""] = /^([^?#]*)(\?[^#]*)?/.exec(currentPath) ?? [];
  const everyone = admin && new URLSearchParams(search).get(KEY) === "true";
  const set = (on: boolean) => {
    const q = new URLSearchParams(search);
    // The page and the open row belong to the list that is left.
    for (const key of [KEY, "page", "open"]) q.delete(key);
    if (on) q.set(KEY, "true");
    onNavigate(route + (q.size ? `?${q}` : ""), { replace: true });
  };
  return { admin, everyone, onEveryone: set };
}

/** Only administrators see it: other people have nothing to choose. */
export function WhoseSwitch({ admin, everyone, onEveryone }: ReturnType<typeof useEveryone>) {
  if (!admin) return null;
  return (
    <SegmentedControl
      label="Whose"
      value={everyone ? "all" : "mine"}
      onChange={(v) => onEveryone(v === "all")}
      options={[{ value: "mine", label: "Mine", text: "Mine" }, { value: "all", label: "Everyone’s", text: "Everyone’s" }]}
    />
  );
}
