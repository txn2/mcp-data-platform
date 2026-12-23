import { useId, useRef } from "react";
import { cn } from "@/lib/utils";
import {
  clientKeysOf,
  registersAutomatically,
  withRegistration,
  withoutRegistration,
} from "./clientRegistration";
import type { ConfigFormProps } from "./fields";

// ClientChoice picks whose client an mcp connection signs in with (#3249): one
// the platform registers when the connection is saved, or one entered by hand.
// What was entered under one choice comes back when it is chosen again.
export function ClientChoice({ config, onChange }: ConfigFormProps) {
  const automatic = registersAutomatically(config);
  const other = useRef<Record<string, unknown>>({});
  const name = useId();

  const choose = (register: boolean) => {
    if (register === automatic) return;
    const back = other.current;
    other.current = clientKeysOf(config);
    onChange(
      register
        ? { ...withRegistration(config), ...back }
        : withoutRegistration(config, back),
    );
  };

  return (
    <fieldset>
      <legend className="mb-1.5 text-xs font-medium">Client</legend>
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
        <Choice
          name={name}
          label="Register automatically"
          help="The platform registers itself with the server's sign-in service. Nothing to copy."
          checked={automatic}
          onChoose={() => choose(true)}
        />
        <Choice
          name={name}
          label="Client id and secret"
          help="For a server where you registered the platform yourself."
          checked={!automatic}
          onChoose={() => choose(false)}
        />
      </div>
    </fieldset>
  );
}

function Choice({
  name,
  label,
  help,
  checked,
  onChoose,
}: {
  name: string;
  label: string;
  help: string;
  checked: boolean;
  onChoose: () => void;
}) {
  const helpID = useId();
  return (
    <label
      className={cn(
        "flex cursor-pointer items-start gap-2 rounded-md border p-3",
        checked && "border-primary bg-primary/5",
      )}
    >
      <input
        type="radio"
        name={name}
        aria-label={label}
        aria-describedby={helpID}
        className="mt-0.5"
        checked={checked}
        onChange={onChoose}
      />
      <span>
        <span className="block text-sm font-medium">{label}</span>
        <span id={helpID} className="block text-xs text-muted-foreground">
          {help}
        </span>
      </span>
    </label>
  );
}
