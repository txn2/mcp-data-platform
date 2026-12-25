import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import * as Slot from "@radix-ui/react-slot";
import { Check, LoaderCircle } from "lucide-react";

import { cn } from "@/lib/utils";
import { Hint } from "./hint";
import { IN_TEXT } from "./in-text";

// Every size is as high as a finger needs on a phone (--control-height), and as
// wide, however short its word is. They differ only beside a mouse. aria-disabled is how a button that says why it
// cannot be used stays reachable, so both forms of "off" look the same.
const buttonVariants = cva(
  "inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-md border border-transparent text-sm font-medium whitespace-nowrap transition-colors outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring disabled:pointer-events-none disabled:opacity-55 aria-disabled:cursor-default aria-disabled:opacity-55 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground hover:brightness-108 active:brightness-95",
        destructive: "bg-destructive-fill text-destructive-foreground hover:brightness-108 active:brightness-95",
        outline: "border-input bg-card text-foreground hover:bg-accent active:bg-muted",
        secondary: "bg-secondary text-secondary-foreground hover:bg-accent active:bg-muted",
        ghost: "text-foreground hover:bg-accent active:bg-muted",
        link: "text-link underline underline-offset-2 hover:decoration-2",
      },
      size: {
        default: "h-control px-3 max-md:min-w-11",
        xs: "h-control gap-1 px-2 text-xs max-md:min-w-11 md:h-7 [&_svg:not([class*='size-'])]:size-3.5",
        sm: "h-control px-3 max-md:min-w-11",
        lg: "h-field px-4 max-md:min-w-11",
        /** A link button inside a sentence, which looks like InnerLink inText. */
        text: `h-auto border-0 px-0 align-baseline font-[inherit] whitespace-normal no-underline hover:underline ${IN_TEXT}`,
        icon: "size-control",
        "icon-xs": "size-control md:size-6 [&_svg:not([class*='size-'])]:size-3.5",
        "icon-sm": "size-control md:size-7",
        "icon-lg": "size-field",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  },
);

type ButtonProps = React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean;
    /** Why the action cannot be used now. The button stays reachable and says so. */
    reason?: React.ReactNode;
    /** What the button is doing. It keeps its width and cannot be pressed again. */
    busy?: string | false | null;
    /** What it has just done, shown until the caller clears it. */
    done?: string | false | null;
    /** For a label that names something of any length: it wraps and is never cut. */
    wrap?: boolean;
  };

/** The label, what replaces it while it runs, and when it is done, in one cell:
 * the button is as wide as the widest, so nothing beside it moves. */
function Faces({ children, busy, done }: Pick<ButtonProps, "children" | "busy" | "done">) {
  const face = "col-start-1 row-start-1 inline-flex items-center justify-center gap-1.5";
  const replaced = Boolean(busy || done);
  return (
    <span className="grid">
      <span className={cn(face, replaced && "invisible")} aria-hidden={replaced || undefined}>
        {children}
      </span>
      {replaced && (
        <span className={face}>
          {busy ? <LoaderCircle className="animate-spin motion-reduce:animate-none" aria-hidden /> : <Check aria-hidden />}
          {busy || done}
        </span>
      )}
    </span>
  );
}

/** The real button, which reads as off while it runs or has a reason to be. */
function PlainButton({ busy, done, reason, explains, onClick, children, ...props }: Omit<ButtonProps, "asChild" | "variant" | "size" | "wrap"> & { /** It is one that can have a reason, now or later. */ explains: boolean }) {
  const off = Boolean(reason || busy);
  const button = (
    <button
      aria-disabled={off || undefined}
      aria-busy={busy ? true : undefined}
      onClick={off ? (e) => e.preventDefault() : onClick}
      {...props}
    >
      {busy || done ? <Faces busy={busy} done={done}>{children}</Faces> : children}
    </button>
  );
  return explains ? <Hint text={reason}>{button}</Hint> : button;
}

function Button({ className, variant = "default", size = "default", asChild = false, wrap, busy, done, ...rest }: ButtonProps) {
  const { reason, ...props } = rest;
  const shared = {
    "data-slot": "button",
    "data-variant": variant,
    "data-size": size,
    className: cn(
      buttonVariants({ variant, size }),
      wrap && "h-auto min-h-control min-w-0 shrink py-1.5 text-left [overflow-wrap:anywhere] whitespace-normal",
      className,
    ),
  };
  // A link dressed as a button goes somewhere: it is never running or off.
  if (asChild) return <Slot.Root {...shared} {...props} />;
  return <PlainButton {...shared} busy={busy} done={done} reason={reason} explains={"reason" in rest} {...props} />;
}

/** A button that shows only an icon. Its name is read aloud, and shown when it
 * is pointed at, reached by keyboard or touched while it is off. */
function IconButton({
  label,
  reason,
  size = "icon",
  variant = "ghost",
  onClick,
  ...props
}: Omit<ButtonProps, "asChild" | "busy" | "done" | "aria-label"> & { label: string }) {
  return (
    <Hint text={reason ? <>{label}. {reason}</> : label} describes={Boolean(reason)} touch={Boolean(reason)}>
      <Button
        type="button"
        size={size}
        variant={variant}
        aria-label={label}
        aria-disabled={reason ? true : undefined}
        onClick={reason ? (e) => e.preventDefault() : onClick}
        {...props}
      />
    </Hint>
  );
}

export { Button, IconButton, buttonVariants };
export type { ButtonProps };
