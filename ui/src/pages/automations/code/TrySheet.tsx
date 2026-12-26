import { useState } from "react";

import { useFormQuestions, type FormField, type FormQuestions } from "@/api/automations/code";
import { Button } from "@/components/ui/button";
import { CheckField, ChecksField, RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Loading, Note, NotLoaded } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { ValueFields } from "../run/ValueFields";
import { startValues, toSend, type Values } from "../run/values";
import { titleOf } from "../words";
import { isForm } from "./codeWords";
import type { Code } from "./useCode";

type Writing = "nothing" | "really";

function WritingField({ value, onChange, form }: { value: Writing; onChange: (value: Writing) => void; form: boolean }) {
  return (
    <RadioField
      label="Writing"
      value={value}
      onChange={onChange}
      options={[
        { value: "nothing", label: "Write nothing", help: "It stops before the first step that would save, change or send something. Files are not written. You see their size and number of rows." },
        { value: "really", label: "Write data", help: form ? "It changes data in the same way as a real submission. This cannot be undone." : "It writes files and changes data. The memory for the next run is not changed. This cannot be undone." },
      ]}
    />
  );
}

interface Props {
  one: One;
  code: Code;
  /** The second choice is made already, after a try that stopped before it would write. */
  writes: boolean;
  onClose: () => void;
}

function Frame({ one, code, onClose, about, writing, dirty, onSubmit, children }: Omit<Props, "writes"> & { about: string; writing: Writing; dirty: boolean; onSubmit: () => void; children: React.ReactNode }) {
  const really = writing === "really";
  return (
    <Sheet
      open
      title={code.dirty ? "Try your changes" : `Try version ${sayCount(one.full.contract.version)}`}
      about={titleOf(one.row)}
      dirty={dirty}
      onClose={onClose}
      onSubmit={() => { onClose(); onSubmit(); }}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" variant={really ? "destructive" : "default"}>{really ? "Try and write" : "Try"}</Button></>}
    >
      <p>{about}</p>
      {children}
    </Sheet>
  );
}

function TryRun(props: Props) {
  const { one, code } = props;
  const { params } = one.full.contract;
  const [start] = useState(() => startValues(params));
  const [values, setValues] = useState<Values>(start);
  const [writing, setWriting] = useState<Writing>(props.writes ? "really" : "nothing");
  return (
    <Frame {...props} writing={writing} dirty={values !== start} about="It runs once with your rights and with real data." onSubmit={() => void code.tryIt(toSend(params, values), writing === "really")}>
      <ValueFields automation={one.id} params={params} values={values} onChange={setValues} />
      <WritingField value={writing} onChange={setWriting} form={false} />
    </Frame>
  );
}

interface AnswerProps {
  field: FormField;
  value: unknown;
  onChange: (value: unknown) => void;
}

const textOf = (value: unknown) => (typeof value === "string" ? value : value === undefined || value === null ? "" : String(value));

function Choices({ field: f, value, onChange }: AnswerProps) {
  const items = (f.choices ?? []).map((c) => ({ id: c.value, name: c.label ?? c.value }));
  const frame = { label: f.label ?? f.name, help: f.help, required: f.required };
  if (f.type === "multiple_choice") return <ChecksField {...frame} options={items.map((c) => ({ value: c.id, label: c.name }))} value={Array.isArray(value) ? value.map(String) : []} onChange={onChange} />;
  return <PickOneField {...frame} source={{ word: ["answer", "answers"], placeholder: "Search", items }} value={items.some((c) => c.id === value) ? textOf(value) : null} onChange={onChange} />;
}

/** The field for one question of a form. */
function Answer(props: AnswerProps) {
  const { field: f } = props;
  const frame = { label: f.label ?? f.name, help: f.help, required: f.required };
  if (f.type === "single_choice" || f.type === "multiple_choice") return <Choices {...props} />;
  return <Written frame={frame} {...props} />;
}

function Written({ field: f, value, onChange, frame }: AnswerProps & { frame: { label: string; help?: string; required?: boolean } }) {
  if (f.sensitive) return <SecretField {...frame} stored={false} help="The answer is encrypted, so it is not filled in." value={textOf(value)} onChange={(v) => onChange(v ?? "")} />;
  switch (f.type) {
    case "number": return <NumberField {...frame} min={f.min} max={f.max} decimals value={typeof value === "number" ? value : null} onChange={onChange} />;
    case "date": return <DateField {...frame} value={textOf(value)} onChange={onChange} />;
    case "checkbox": return <CheckField label={frame.label} help={f.help} value={value === true} onChange={onChange} />;
    case "long_text": return <TextAreaField {...frame} max={f.max_length} value={textOf(value)} onChange={onChange} />;
    case "file": return <Note title={frame.label}>A file cannot be sent in a try.</Note>;
    default: return <TextField {...frame} max={f.max_length} value={textOf(value)} onChange={onChange} />;
  }
}

const filled = (values: Values) => Object.fromEntries(Object.entries(values).filter(([, v]) => v !== "" && v !== undefined && v !== null));

function TryAnswers(props: Props & { questions: FormQuestions }) {
  const { code, questions: { fields = [], values: last = {} } } = props;
  const [values, setValues] = useState<Values>(last);
  const [writing, setWriting] = useState<Writing>(props.writes ? "really" : "nothing");
  const known = Object.keys(last).length > 0;
  return (
    <Frame {...props} writing={writing} dirty={values !== last} about={`It sends the form once, with your rights.${known ? " These are the values of the last submission. Change them if you like." : ""}`} onSubmit={() => void code.tryForm(filled(values), writing === "really")}>
      {fields.filter((f) => f.type !== "hidden").map((f) => <Answer key={f.name} field={f} value={values[f.name]} onChange={(v) => setValues({ ...values, [f.name]: v })} />)}
      <WritingField value={writing} onChange={setWriting} form />
    </Frame>
  );
}

function TryForm(props: Props) {
  const { one, code, onClose } = props;
  const asked = useFormQuestions(one.id, code.text, true);
  if (asked.data && !asked.data.refusal) return <TryAnswers {...props} questions={asked.data} />;
  const why = asked.data?.refusal;
  return (
    <Sheet open kind="small" title="Try the form" about={titleOf(one.row)} dirty={false} onClose={onClose} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>
      {why && <Note tone="warn" title="It cannot be tried now">{why}</Note>}
      {asked.isError && <NotLoaded small what="The questions of the form" still="Your code is still here." onRetry={() => void asked.refetch()} />}
      {asked.isPending && <Loading label="Reading the questions" />}
    </Sheet>
  );
}

/** Runs the code as it stands here once, saved or not. */
export const TrySheet = (props: Props) => (isForm(props.code.text) ? <TryForm {...props} /> : <TryRun {...props} />);
