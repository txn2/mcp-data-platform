import type { ReactNode } from "react";

import type { OfHandler } from "@/api/automations/of";
import type { HandlerType } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { ItemLink } from "@/components/ui/values";
import { plural } from "@/lib/values";
import type { One } from "../../page/useOne";
import { linkTo, toAutomation } from "../../routes";
import { nameOf as questionOf } from "../../run/values";
import { quoted, titleOf } from "../../words";
import { kindName } from "../handlerWords";

/** What the sheets of a new and of a changed handler have in common. */

interface Props {
  one: One;
  type: HandlerType;
  now?: OfHandler;
  title?: string;
  send?: string;
  dirty: boolean;
  busy: boolean;
  /** Why it cannot be saved now. */
  reason?: string;
  failure: string;
  clash: ReactNode;
  onClose: () => void;
  onSave: () => void;
  children: ReactNode;
}

export function HandlerWindow({ one, type, now, title, send, dirty, busy, reason, failure, clash, onClose, onSave, children }: Props) {
  const kind = kindName(type);
  return (
    <Sheet
      open
      kind="side"
      wide
      title={title ?? (now ? `Change the ${kind}` : `New ${kind}`)}
      about={titleOf(one.row)}
      onClose={onClose}
      dirty={dirty}
      busy={busy}
      onSubmit={onSave}
      failure={clash || (failure && <Note tone="error" title={`The ${kind} was not saved`}>{failure}</Note>)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" reason={reason} busy={busy && "Saving…"}>{send ?? (now ? "Save" : `Add ${kind}`)}</Button></>}
    >
      {children}
    </Sheet>
  );
}

const missingValues = ({ full }: One) => (full.contract.params ?? []).filter((p) => p.required && p.default === undefined);

/** Why an event or a version cannot start this automation, or "". The server refuses it too. */
export function whyNotStart(one: One): string {
  const [first] = missingValues(one);
  if (first) return `It cannot be saved yet. Give ${quoted(questionOf(first), 60)} a usual value in the code first.`;
  return one.full.contract.enabled ? "" : "It cannot be saved yet. Turn the automation on first.";
}

/** The same, at the top of the form, with the way out. */
export function CannotStart({ one, type, what }: { one: One; type: HandlerType; /** "An event" */ what: string }) {
  const missing = missingValues(one);
  const [first] = missing;
  const to = toAutomation(one.id, "source", one.base);
  if (first) {
    const them = missing.length > 1 ? "them" : "it";
    return (
      <Note tone="warn" title={`${what} cannot start this automation yet.`}>
        It needs a value for {quoted(questionOf(first), 60)}{missing.length > 1 && ` and ${plural(missing.length - 1, "other value")}`}, and {what.toLowerCase()} gives none. Give {them} a usual value in the code first. <ItemLink name="Open the code" href={linkTo(to)} onOpen={() => one.go(to)} />
      </Note>
    );
  }
  return one.full.contract.enabled ? null : <Note tone="warn" title="The automation is turned off.">Turn it on first, then save the {kindName(type)}.</Note>;
}

/** The environment that a new handler starts with: the last one, which is the live one. */
export const environmentOf = (environments: string[], now?: OfHandler): string => now?.environment ?? environments[environments.length - 1] ?? "";

/** Where an automation of an application runs. */
export function EnvironmentField({ environments, value, onChange, taken = [] }: { environments: string[]; value: string; onChange: (v: string) => void; /** The environments that have one already. */ taken?: string[] }) {
  if (environments.length === 0) return null;
  return (
    <ListField
      label="Environment"
      required
      help="It runs the version of this environment, with its connections and secrets."
      value={value || null}
      onChange={onChange}
      options={environments.map((e) => ({ value: e, label: taken.includes(e) ? `${e}, has a webhook for this source` : e }))}
      error={taken.includes(value) ? `${value} already has a webhook for this source. Choose another environment, or delete that webhook first.` : undefined}
    />
  );
}
