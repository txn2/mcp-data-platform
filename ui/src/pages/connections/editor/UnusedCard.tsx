import type { Config } from "@/api/admin/hooks/connectionEditor";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { toast } from "@/lib/toast";
import { settingName } from "../settingNames";
import { textOf } from "./config";
import { useEditor } from "./context";
import { probablyMeant } from "./unused";

const sayShort = (config: Config, key: string): string => textOf(config, key) || JSON.stringify(config[key] ?? "");

/** Settings that are stored and that this kind of connection does not read. */
export function UnusedCard() {
  const { kind, connection, config, set } = useEditor();
  const keys = (connection?.unused ?? []).filter((k) => k in config && k !== "openapi_spec");
  if (keys.length === 0) return null;
  const remove = (key: string) => {
    const was = config[key];
    set({ [key]: undefined });
    toast({ text: "Removed. It is gone after you save.", undo: () => set({ [key]: was }) });
  };
  return (
    <SectionCard title="Settings that do nothing">
      <p>They are stored with this connection, but a connection of this kind does not read them.</p>
      <ul className="mt-2 grid gap-2">
        {keys.map((key) => {
          const meant = probablyMeant(kind, key);
          return (
            <li key={key} className="flex items-start justify-between gap-2">
              <div className="min-w-0 wrap-anywhere">
                <code className="font-mono text-code">{key}</code> <span className="text-muted-foreground">{sayShort(config, key).slice(0, 200)}</span>
                {meant && <p className="text-xs text-muted-foreground">Perhaps “{settingName(kind, meant)}” was meant.</p>}
              </div>
              <Button type="button" variant="outline" aria-label={`Remove ${key}`} onClick={() => remove(key)}>Remove</Button>
            </li>
          );
        })}
      </ul>
    </SectionCard>
  );
}
