import { useState } from "react";
import { Database } from "lucide-react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { addRule, changeRule, deleteRule, inputOf, useRuleChange, useRules, type EnrichmentRule } from "@/api/admin/hooks/enrichmentRules";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { pageOf } from "../words";
import { nameOf } from "./draft";
import { RuleForm } from "./RuleForm";
import { RuleList } from "./RuleList";
import { bareTool } from "./words";

interface Props {
  connection: ListedConnection;
  currentPath: string;
  go: (path: string) => void;
}

/** Turning rules on and off and deleting them, each with a way back. */
function useDoing(connection: string) {
  const change = useRuleChange(connection);
  const [busy, setBusy] = useState("");
  const undo = (send: () => Promise<unknown>) => () => change.mutateAsync(send);
  const nothing = () => undefined;
  const turn = (r: EnrichmentRule, on: boolean) => {
    setBusy(r.id);
    let after = r;
    change.mutate(async () => { after = await changeRule(connection, r, { ...inputOf(r), enabled: on }); }, {
      onSuccess: () => toastWithUndo(on ? "The rule was turned on. It applies from the next response." : "The rule was turned off. It no longer applies from the next response.", undo(() => changeRule(connection, after, { ...inputOf(r), enabled: !on })), nothing),
      // A rule whose query does more than read says so here.
      onError: (e) => toast({ text: `The rule could not be turned ${on ? "on" : "off"}: ${e.message}` }),
      onSettled: () => setBusy(""),
    });
  };
  const remove = async (r: EnrichmentRule) => {
    await change.mutateAsync(() => deleteRule(connection, r.id));
    toastWithUndo("The rule was deleted", undo(() => addRule(connection, inputOf(r))), nothing, "The rule was restored. It runs after the other rules.");
  };
  return { busy, turn, remove };
}

function Rules({ connection: c, currentPath, go, rules }: Props & { rules: EnrichmentRule[] }) {
  const query = new URLSearchParams(/\?([^#]*)/.exec(currentPath)?.[1]);
  const list = pageOf(c, "enrichment");
  const at = (id: string, more: Record<string, string> = {}) => `${list}?${new URLSearchParams({ rule: id, ...more })}`;
  const { busy, turn, remove } = useDoing(c.name);
  const [deleting, setDeleting] = useState<EnrichmentRule | null>(null);
  const id = query.get("rule");
  const rule = rules.find((r) => r.id === id);
  if (id && (rule || id === "new")) return <RuleForm key={`${id}/${query.get("from") ?? ""}`} connection={c.name} rules={rules} rule={rule} copy={rules.find((r) => r.id === query.get("from"))} back={list} go={go} />;
  return (
    <>
      {id && <p role="status" className="mb-3">This rule was deleted, or the link is incorrect.</p>}
      <RuleList rules={rules} connection={c.name} hrefOf={(one) => at(one)} go={go} busy={busy} onTurn={turn} onAdd={() => go(at("new"))} onCopy={(r) => go(at("new", { from: r.id }))} onDelete={setDeleting} />
      {deleting && (
        <ConfirmDialog
          open onOpenChange={() => setDeleting(null)} title={`Delete ${nameInTitle(nameOf(deleting), "rule")}?`} name={nameOf(deleting)} confirmLabel="Delete rule"
          description={<>Responses of {bareTool(c.name, deleting.tool_name)} will no longer contain “{deleting.merge_strategy.path}”. The source data is not deleted.</>}
          onConfirm={async () => { await remove(deleting); setDeleting(null); }}
        />
      )}
    </>
  );
}

/** The rules that add own data to the answers of an MCP server (#3466). */
export function EnrichmentTab(props: Props) {
  const { data, error, refetch } = useRules(props.connection.name);
  if (data) return <Rules {...props} rules={data} />;
  // A server without a database has no such route.
  if ((error as { status?: number } | null)?.status === 404) return <Say icon={Database} title="Rules are not available on this server">Rules require a database, and this server has none.</Say>;
  return <SectionCard title="Rules">{error ? <NotLoaded small what="The rules" still="The rules still work." onRetry={() => void refetch()} /> : <Loading label="Loading the rules"><LoadingRows rows={5} /></Loading>}</SectionCard>;
}
