import * as React from "react";
import { ChevronDown, Ellipsis, type LucideIcon } from "lucide-react";

import { Button, IconButton, type ButtonProps } from "./button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
} from "./dropdown-menu";

/** One action in a menu. `reason` turns it off and says why, in place of `hint`. */
export interface Action {
  id: string;
  label: string;
  icon?: LucideIcon;
  hint?: string;
  reason?: string;
  shortcut?: string;
  onSelect: () => void;
}

/** One of several choices, of which one is chosen. */
export interface Choice {
  value: string;
  label: string;
  hint?: string;
}

interface MenuBody {
  /** What the actions are about, when the menu does not sit beside its name. */
  heading?: React.ReactNode;
  /** Groups of actions, with a line between them. */
  groups?: Action[][];
  /** What deletes or removes something: always last, below a line, in red. */
  destructive?: Action[];
  choices?: { label: string; value: string; options: Choice[]; onChange: (value: string) => void };
}

function Words({ label, hint }: { label: string; hint?: string }) {
  return (
    <span className="min-w-0 flex-1 break-words">
      <span className="block font-medium">{label}</span>
      {hint && <span className="block text-xs text-muted-foreground">{hint}</span>}
    </span>
  );
}

function Item({ action, destructive }: { action: Action; destructive?: boolean }) {
  const Icon = action.icon;
  return (
    <DropdownMenuItem
      variant={destructive ? "destructive" : "default"}
      aria-disabled={action.reason ? true : undefined}
      // Off, but still reachable, so that the reason is read.
      onSelect={(e) => (action.reason ? e.preventDefault() : action.onSelect())}
    >
      {Icon && <Icon aria-hidden />}
      <Words label={action.label} hint={action.reason ?? action.hint} />
      {action.shortcut && <DropdownMenuShortcut>{action.shortcut}</DropdownMenuShortcut>}
    </DropdownMenuItem>
  );
}

function Choices({ choices }: { choices: NonNullable<MenuBody["choices"]> }) {
  return (
    <>
      <DropdownMenuLabel className="text-xs font-semibold text-muted-foreground">{choices.label}</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={choices.value} onValueChange={choices.onChange}>
        {choices.options.map((o) => (
          <DropdownMenuRadioItem key={o.value} value={o.value}>
            <Words label={o.label} hint={o.hint} />
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
    </>
  );
}

function Body({ heading, groups = [], destructive = [], choices }: MenuBody) {
  const filled = groups.filter((g) => g.length > 0);
  const parts: React.ReactNode[] = [
    ...(choices ? [<Choices key="choices" choices={choices} />] : []),
    ...filled.map((g, i) => <React.Fragment key={i}>{g.map((a) => <Item key={a.id} action={a} />)}</React.Fragment>),
    ...(destructive.length ? [<React.Fragment key="end">{destructive.map((a) => <Item key={a.id} action={a} destructive />)}</React.Fragment>] : []),
  ];
  return (
    <DropdownMenuContent align="end" className="w-68">
      {heading && <DropdownMenuLabel className="border-b pb-2 font-semibold break-words">{heading}</DropdownMenuLabel>}
      {parts.map((part, i) => (
        <React.Fragment key={i}>
          {i > 0 && <DropdownMenuSeparator />}
          {part}
        </React.Fragment>
      ))}
    </DropdownMenuContent>
  );
}

const isEmpty = ({ groups = [], destructive = [], choices }: MenuBody) =>
  !choices && !destructive.length && groups.every((g) => g.length === 0);

/** The rest of what can be done with one thing, behind three dots. */
export function ActionMenu({
  label,
  variant = "ghost",
  size = "icon",
  tabIndex,
  text,
  ...body
}: MenuBody & { label: string; /** Shown in place of the three dots, such as "+2". */ text?: string; variant?: ButtonProps["variant"]; size?: ButtonProps["size"]; /** -1 where Tab reaches only one menu of many, as in a tree. */ tabIndex?: number }) {
  if (isEmpty(body)) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        {text
          ? <Button type="button" variant={variant} size="xs" aria-label={label} tabIndex={tabIndex}>{text}</Button>
          : <IconButton label={label} variant={variant} size={size} tabIndex={tabIndex}><Ellipsis aria-hidden /></IconButton>}
      </DropdownMenuTrigger>
      <Body {...body} />
    </DropdownMenu>
  );
}

/** One action, with the other ways to do it behind the arrow beside it. */
export function SplitButton({
  menuLabel,
  heading,
  groups,
  destructive,
  choices,
  className,
  variant = "default",
  ...button
}: MenuBody & Omit<ButtonProps, "asChild" | "size"> & { menuLabel: string }) {
  return (
    <span className="inline-flex max-w-full">
      <Button variant={variant} className={`min-w-0 rounded-r-none ${className ?? ""}`} {...button} />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant={variant}
            size="icon"
            aria-label={menuLabel}
            disabled={Boolean(button.busy)}
            className="rounded-l-none border-l-card/40"
          >
            <ChevronDown aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <Body heading={heading} groups={groups} destructive={destructive} choices={choices} />
      </DropdownMenu>
    </span>
  );
}
