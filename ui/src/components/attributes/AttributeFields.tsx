import { useRef } from "react";
import { ArrowUp, ChevronDown, Plus, X } from "lucide-react";

import { useProjectConnections } from "@/api/portal/hooks/linkCandidates";
import { Button, IconButton } from "@/components/ui/button";
import { ChecksField, ListField, SegmentField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { addressItem, usePeopleSource } from "@/lib/pickerPeople";
import { LABELED_TYPES } from "./attributeFormat";
import { DURATION_FORMS, durationProblem } from "./duration";
import { newEntry, type DraftEntry, type EditableAttribute } from "./attributeDraft";

// The field each attribute is filled in with, by its type.

interface FieldsProps {
  attribute: EditableAttribute;
  entries: DraftEntry[];
  onChange: (entries: DraftEntry[]) => void;
  /** Why the server refused it. */
  error?: string;
  /** It may not be saved empty. */
  required?: boolean;
  /** What people called the entries so far. */
  labels?: string[];
}

interface OneProps extends Omit<FieldsProps, "entries" | "onChange"> {
  label: string;
  help?: string;
  text: string;
  currency: string;
  onText: (text: string) => void;
  onCurrency: (currency: string) => void;
}

const CURRENCIES = { USD: "US dollars", EUR: "Euros", GBP: "British pounds", CAD: "Canadian dollars", JPY: "Japanese yen", CHF: "Swiss francs", MXN: "Mexican pesos" };

const phone = (v: string) => (/^\+[\d ()-]{7,}$/.test(v.trim()) ? "" : "Enter a phone number with the country code, such as +1 312 555 0142.");
const link = (v: string) => (/^https?:\/\/[^\s]+\.[^\s]+$/.test(v.trim()) ? "" : "Enter a full web address, such as https://drawings.example.com/harbor.");

const numberOf = (text: string) => (text.trim() === "" || Number.isNaN(Number(text)) ? null : Number(text));
const numberText = (n: number | null) => (n === null ? "" : String(n));

function Money({ label, help, required, error, text, currency, onText, onCurrency }: OneProps) {
  const known = Object.entries(CURRENCIES).map(([value, name]) => ({ value, label: `${value}, ${name}` }));
  const options = currency && !(currency in CURRENCIES) ? [{ value: currency, label: currency }, ...known] : known;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,11rem)] items-end gap-2">
      <NumberField label={label} help={help} required={required} error={error} decimals min={0} example="12,500" value={numberOf(text)} onChange={(n) => onText(numberText(n))} />
      <ListField label="Currency" value={currency || "USD"} onChange={onCurrency} options={options} />
    </div>
  );
}

/** Somebody the portal does not know yet can be named by their address. */
const byAddress = (text: string) => addressItem(text, "Not registered yet");

function PersonOne({ label, help, required, error, text, onText }: OneProps) {
  const source = usePeopleSource({ accept: byAddress });
  const known = text ? [{ id: text, name: text, email: text }] : [];
  return <PickOneField label={label} help={help} required={required} error={error} empty="None" source={source} known={known} value={text || null} onChange={(v) => onText(v ?? "")} />;
}

function ConnectionOne({ label, help, required, error, text, onText }: OneProps) {
  const { data, isError, refetch } = useProjectConnections();
  const names = data ?? [];
  const source = { word: ["connection", "connections"] as [string, string], placeholder: "Search connections", items: names.map((name) => ({ id: name, name })), loading: !data && !isError, failed: isError, onRetry: () => void refetch() };
  return <PickOneField label={label} help={help} required={required} error={error} empty="None" source={source} known={text ? [{ id: text, name: text }] : []} value={text || null} onChange={(v) => onText(v ?? "")} />;
}

/** From here on a list is searched, not read. */
const MANY = 10;
const optionSource = (a: EditableAttribute) => ({ word: ["choice", "choices"] as [string, string], placeholder: `Search ${a.label.toLowerCase()}`, items: (a.options ?? []).map((o) => ({ id: o.key, name: o.label })) });

function ChoiceOne({ attribute: a, label, help, required, error, text, onText }: OneProps) {
  if ((a.options ?? []).length > MANY) return <PickOneField label={label} help={help} required={required} error={error} empty="Not set" source={optionSource(a)} known={text ? [{ id: text, name: text }] : []} value={text || null} onChange={(v) => onText(v ?? "")} />;
  const options = (a.options ?? []).map((o) => ({ value: o.key, label: o.label }));
  const offered = text && !options.some((o) => o.value === text) ? [...options, { value: text, label: text }] : options;
  return <ListField label={label} help={help} required={required} error={error} value={text} onChange={onText} options={required ? offered : [{ value: "", label: "Not set" }, ...offered]} />;
}

const numeric = (decimals: boolean) => function NumberOne({ attribute: a, label, help, required, error, text, onText }: OneProps) {
  return <NumberField label={label} help={help} required={required} error={error} decimals={decimals} unit={a.unit} value={numberOf(text)} onChange={(n) => onText(numberText(n))} />;
};

const YES_NO = [{ value: "yes", label: "Yes" }, { value: "no", label: "No" }, { value: "", label: "Not set" }];

const ONE: Record<EditableAttribute["type"], React.ComponentType<OneProps>> = {
  text: ({ label, help, required, error, text, onText }) => <TextField label={label} help={help} required={required} error={error} value={text} onChange={onText} />,
  long_text: ({ label, help, required, error, text, onText }) => <TextAreaField label={label} help={help} required={required} error={error} value={text} onChange={onText} />,
  whole_number: numeric(false),
  number: numeric(true),
  money: Money,
  duration: ({ label, help, required, error, text, onText }) => <TextField label={label} help={help ? `${help} ${DURATION_FORMS}.` : DURATION_FORMS} required={required} error={error} example="1h 30m" value={text} onChange={onText} check={durationProblem} />,
  yes_no: ({ label, help, required, error, text, onText }) => <SegmentField label={label} help={help} required={required} error={error} value={text} onChange={onText} options={YES_NO} />,
  date: ({ label, help, required, error, text, onText }) => <DateField label={label} help={help} required={required} error={error} value={text} onChange={onText} />,
  choice: ChoiceOne,
  email: ({ label, help, required, error, text, onText }) => <TextField kind="email" label={label} help={help} required={required} error={error} example="casey@supplier.example" value={text} onChange={onText} />,
  phone: ({ label, help, required, error, text, onText }) => <TextField label={label} help={help ?? "Start with + and the country code."} required={required} error={error} example="+1 312 555 0142" value={text} onChange={onText} check={phone} />,
  link: ({ label, help, required, error, text, onText }) => <TextField label={label} help={help ?? "A link that starts with https://."} required={required} error={error} example="https://drawings.example.com/harbor" value={text} onChange={onText} check={link} />,
  person: PersonOne,
  connection: ConnectionOne,
};

/** Several choices: ticked in a short list, looked up in a long one. */
function Choices({ attribute: a, entries, onChange, error, required = a.required }: FieldsProps) {
  const value = entries.map((e) => e.text);
  const shared = { label: a.label, help: a.help, required, error, value, onChange: (keys: string[]) => onChange(keys.map((k) => entries.find((e) => e.text === k) ?? newEntry("", k))) };
  const options = a.options ?? [];
  if (options.length > MANY) return <PickManyField {...shared} empty="None" source={optionSource(a)} known={value.map((id) => ({ id, name: id }))} />;
  return <ChecksField {...shared} options={options.map((o) => ({ value: o.key, label: o.label }))} />;
}

/** An attribute that takes one value, or a row of fields for one that takes several. */
export function AttributeField(props: FieldsProps) {
  const { attribute: a, entries, onChange, error, required = a.required } = props;
  if (a.multiple && a.type === "choice") return <Choices {...props} />;
  if (a.multiple) return <Several {...props} />;
  const One = ONE[a.type];
  const entry = entries[0] ?? newEntry(a.currency);
  // The currency that is shown is the one that is sent, chosen or not.
  const currency = entry.currency || a.currency || "USD";
  const set = (part: Partial<DraftEntry>) => onChange([{ ...entry, currency, ...part }]);
  return <One attribute={a} label={a.label} help={a.help} required={required} error={error} text={entry.text} currency={currency} onText={(text) => set({ text })} onCurrency={(currency) => set({ currency })} />;
}

const MOST = 50;

/** One entry a place further up. */
const raised = <T,>(all: T[], i: number): T[] => [...all.slice(0, i - 1), all[i]!, all[i - 1]!, ...all.slice(i + 1)];

function Several({ attribute: a, entries, onChange, error, required = a.required, labels = [] }: FieldsProps) {
  const box = useRef<HTMLFieldSetElement>(null);
  const One = ONE[a.type];
  const shown = entries.length > 0 ? entries : [newEntry(a.currency)];
  const change = (row: number, part: Partial<DraftEntry>) => onChange(shown.map((e) => (e.row === row ? { ...e, ...part } : e)));
  const labeled = LABELED_TYPES.includes(a.type);
  const drop = (row: number) => {
    onChange(shown.filter((e) => e.row !== row));
    box.current?.querySelector<HTMLElement>("[data-add]")?.focus();
  };
  return (
    <fieldset ref={box} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      <legend className="mb-1 font-semibold">{a.label}</legend>
      {a.help && <p className="text-xs text-muted-foreground">{a.help}</p>}
      {shown.map((e, i) => {
        const called = shown.length === 1 ? a.label : `${a.label} ${i + 1}`;
        const first = i === 0 && { required, error };
        const name = e.text || called;
        return (
          <div key={e.row} className="flex items-end gap-1 max-md:flex-wrap max-md:border-b max-md:pb-3">
            <div className="min-w-0 flex-1 max-md:basis-full">
              <One attribute={a} label={called} {...first} text={e.text} currency={e.currency || a.currency || "USD"} onText={(text) => change(e.row, { text })} onCurrency={(currency) => change(e.row, { currency })} />
            </div>
            {labeled && <Called label={`Name of ${called}`} value={e.label} labels={labels} onChange={(label) => change(e.row, { label })} />}
            {i > 0 && <IconButton label={`Move ${name} up`} variant="ghost" onClick={() => onChange(raised(shown, i))}><ArrowUp aria-hidden /></IconButton>}
            {(shown.length > 1 || e.text !== "") && <IconButton label={`Remove ${name}`} variant="ghost" onClick={() => drop(e.row)}><X aria-hidden /></IconButton>}
          </div>
        );
      })}
      {shown.length < MOST
        ? <Button type="button" data-add variant="link" className="justify-self-start px-0" onClick={() => onChange([...shown, newEntry(a.currency)])}><Plus aria-hidden />Add another</Button>
        : <p className="text-xs text-muted-foreground">The limit is {MOST}.</p>}
      {shown.length > MOST * 0.8 && shown.length < MOST && <p className="text-xs text-muted-foreground">{shown.length} of {MOST}</p>}
    </fieldset>
  );
}

const LABEL_MAX = 40;

/** What one entry is called, with the words used so far to choose from. */
function Called({ label, value, labels, onChange }: { label: string; value: string; labels: string[]; onChange: (label: string) => void }) {
  return (
    <div className="flex w-40 items-end max-md:flex-1">
      <TextField className="min-w-0 flex-1" label="Name" help={undefined} max={value.length > LABEL_MAX * 0.8 ? LABEL_MAX : undefined} value={value} onChange={(v) => onChange(v.slice(0, LABEL_MAX))} />
      {labels.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild><IconButton label={`${label}: values in use`} variant="ghost"><ChevronDown aria-hidden /></IconButton></DropdownMenuTrigger>
          <DropdownMenuContent align="end">{labels.map((l) => <DropdownMenuItem key={l} onSelect={() => onChange(l)}>{l}</DropdownMenuItem>)}</DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}
