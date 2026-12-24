import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import * as Slot from "@radix-ui/react-slot";

import { cn } from "@/lib/utils";

const STATUS = "rounded-none px-0 text-foreground before:size-2.25 before:shrink-0 before:content-[''] has-[>svg]:before:hidden";

const badgeVariants = cva(
  "inline-flex w-fit max-w-full shrink-0 items-center justify-center gap-1 overflow-hidden rounded-sm border border-transparent px-1.75 py-0.5 text-xs leading-4 font-normal whitespace-nowrap focus-visible:ring-2 focus-visible:ring-ring [&>svg]:pointer-events-none [&>svg]:size-3",
  {
    variants: {
      variant: {
        default: "bg-selected font-semibold text-link",
        secondary: "border-border bg-muted text-foreground [a&]:hover:border-input",
        destructive: "bg-destructive-fill text-destructive-foreground",
        outline: "border-border text-foreground [a&]:hover:bg-accent",
        ghost: "[a&]:hover:bg-accent",
        link: "text-link underline-offset-4 [a&]:hover:underline",
        // A status is a shape and a word, never a colored box (lib/status has
        // the words). An icon, where there is one, is the shape.
        success: cn(STATUS, "before:rounded-full before:bg-ok [&>svg]:text-ok"),
        warning: cn(STATUS, "before:bg-warn before:[clip-path:polygon(50%_0,100%_100%,0_100%)] [&>svg]:text-warn"),
        danger: cn(STATUS, "before:scale-[.86] before:rotate-45 before:rounded-[1px] before:bg-destructive [&>svg]:text-destructive"),
        info: cn(STATUS, "before:rounded-full before:border-2 before:border-primary [&>svg]:text-link"),
        muted: "border-border bg-muted text-muted-foreground",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  },
);

function Badge({
  className,
  variant = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"span"> &
  VariantProps<typeof badgeVariants> & { asChild?: boolean }) {
  const Comp = asChild ? Slot.Root : "span";

  return (
    <Comp
      data-slot="badge"
      data-variant={variant}
      className={cn(badgeVariants({ variant }), className)}
      {...props}
    />
  );
}

export { Badge, badgeVariants };
