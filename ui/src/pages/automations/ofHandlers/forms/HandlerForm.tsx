import type { HandlersOf, OfHandler } from "@/api/automations/of";
import type { HandlerType } from "@/api/automations/types";
import type { One } from "../../page/useOne";
import { ScheduleSheet } from "../../schedules/ScheduleSheet";
import { AddressForm } from "./AddressForm";
import { CallForm } from "./CallForm";
import { DataForm } from "./DataForm";
import { ProjectForm } from "./ProjectForm";
import { WebhookForm } from "./WebhookForm";

export interface FormProps {
  one: One;
  of: HandlersOf;
  type: HandlerType;
  /** The handler that is changed. Without it, one is added. */
  now?: OfHandler;
  onClose: () => void;
}

const FORMS: Partial<Record<HandlerType, (props: FormProps) => React.ReactNode>> = { endpoint: AddressForm, form: AddressForm, webhook: WebhookForm, data: DataForm, project: ProjectForm, policy: CallForm, transform: CallForm, watch: CallForm };

/** The sheet that adds a handler of a kind, or changes one. */
export function HandlerForm(props: FormProps) {
  const { one: { id, row }, type, now, onClose } = props;
  if (type === "schedule") return <ScheduleSheet automation={{ id, name: row.name, display_name: row.display_name }} schedule={now?.handler} onClose={onClose} />;
  const Form = FORMS[type];
  return Form ? <Form {...props} /> : null;
}
