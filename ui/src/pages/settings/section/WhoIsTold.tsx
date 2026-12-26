import { useMemo, type ReactNode } from "react";

import { useChannels } from "@/api/admin/hooks/channels";
import { useResolvedRecipients, type Recipients } from "@/api/admin/hooks/settingSections";
import { useNames } from "@/api/portal/hooks/names";
import { PickManyField } from "@/components/ui/picker";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { usePeopleSource } from "@/lib/pickerPeople";
import { chosenItems, fromIds, outsider, overMost, placesOf, toIds } from "./recipients";

interface WhoProps {
  /** `setting("recipients")` and `on("recipients")` of the section. */
  setting: Omit<React.ComponentProps<typeof Setting>, "children">;
  field: { label: string; value: Recipients; onChange: (value: Recipients) => void };
  /** The kind of email a person can turn off: "Automations". */
  kind: string;
  /** Who is told anyway, or what the people here can do. */
  about?: ReactNode;
  /** More about when, after the limits. */
  more?: string;
}

/** Who an alert tells: people, everyone with a persona, and channels, in one field (#3503). */
export function WhoIsTold({ setting, field, kind, about, more }: WhoProps) {
  const { value, onChange, label } = field;
  const { data: view } = useResolvedRecipients(value);
  const channels = useChannels();
  const names = useNames(value.people);
  const places = useMemo(() => placesOf(view, channels.data?.channels ?? []), [view, channels.data]);
  const people = usePeopleSource({}, { limit: 20 }, { before: places.filter((p) => p.group === "Personas"), after: places.filter((p) => p.group === "Channels") });
  return (
    <SettingsGroup title="Recipients" about={about}>
      <Setting {...setting} wide>
        <PickManyField
          label={label}
          required
          missing=""
          help={`Up to 50 people, 20 personas and 10 channels. A persona includes everyone who has it, now or later. People get a notification in their Inbox, and an email if they turned on email for ${kind}.${more ? ` ${more}` : ""}`}
          source={{
            ...people,
            word: ["recipient", "recipients"],
            placeholder: value.people.length + value.personas.length + value.channels.length ? "Add another" : "Search people, personas and channels",
            accept: outsider,
            hint: "You can also enter the email address of someone without an account.",
          }}
          known={chosenItems(value, view, places, names)}
          value={toIds(value)}
          limit={overMost}
          onChange={(ids) => onChange(fromIds(ids))}
        />
      </Setting>
    </SettingsGroup>
  );
}
