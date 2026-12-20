import { Lock } from "lucide-react";
import type { AttributeType, AttributeValue, AttributeView } from "@/api/portal/hooks/attributes";
import { usePerson } from "@/components/share/PeopleWithAccess";
import { cn } from "@/lib/utils";
import { shownValue, workPath } from "./attributeFormat";

/** PersonText is someone by name, or by address until the directory answers and when it does not know them. */
export function PersonText({ email }: { email: string }) {
  const { name } = usePerson(email);
  return <>{name || email}</>;
}

/** ValueText is one value as a person reads it. */
export function ValueText({ type, value }: { type: AttributeType; value: AttributeValue }) {
  if (type === "person" && !value.hidden && value.text) return <PersonText email={value.text} />;
  return <>{shownValue(type, value)}</>;
}

/** ManagersLock marks an attribute only managers see. */
export function ManagersLock({ className }: { className?: string }) {
  return <Lock role="img" aria-label="Managers only" className={cn("ml-1 inline size-3.5 align-[-2px]", className)} />;
}

/** How long a value in a table cell may be and still be kept on one line: a code, a date, an amount. */
const WHOLE = 16;

// AttributeValues is everything an item holds for an attribute, each value
// opening all work with it (#3156), with its label beside it. A click on a
// value stays inside, so a row it sits in does not open. Without onNavigate the
// values are words, for a row whose clicks select it.
export function AttributeValues({
  group,
  view,
  onNavigate,
  line,
}: {
  group: string;
  view: AttributeView;
  onNavigate?: (path: string) => void;
  /** All on one line, for a table cell or a row's details. */
  line?: boolean;
}) {
  return (
    <span className={line ? "" : "flex flex-col gap-0.5"}>
      {view.values.map((v, i) => (
        <span key={v.id ?? i} className={line && shownValue(view.type, v).length <= WHOLE ? "whitespace-nowrap" : "min-w-0 [overflow-wrap:anywhere]"}>
          <LinkedValue group={group} view={view} value={v} onNavigate={onNavigate} />
          {v.label && <span className="ml-1.5 text-xs text-muted-foreground">{v.label}</span>}
          {line && i < view.values.length - 1 && ", "}
        </span>
      ))}
    </span>
  );
}

function LinkedValue({ group, view, value, onNavigate }: { group: string; view: AttributeView; value: AttributeValue; onNavigate?: (path: string) => void }) {
  const path = workPath(group, view, value);
  if (!path || !onNavigate) {
    return (
      <span className={cn("whitespace-pre-line", value.hidden && "text-muted-foreground")}>
        <ValueText type={view.type} value={value} />
      </span>
    );
  }
  return (
    <button
      type="button"
      className="text-left text-primary hover:underline"
      onClick={(e) => {
        e.stopPropagation();
        onNavigate(path);
      }}
    >
      <ValueText type={view.type} value={value} />
    </button>
  );
}
