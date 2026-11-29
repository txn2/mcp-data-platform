import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import * as Slot from "@radix-ui/react-slot";

import { cn } from "@/lib/utils";

const badgeVariants = cva(
  "inline-flex w-fit max-w-full shrink-0 items-center justify-center gap-1 overflow-hidden rounded-full border border-transparent px-2 py-0.5 text-xs font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 [&>svg]:pointer-events-none [&>svg]:size-3",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground [a&]:hover:bg-primary/90",
        secondary:
          "bg-secondary text-secondary-foreground [a&]:hover:bg-secondary/90",
        destructive:
          "bg-destructive-fill text-white focus-visible:ring-destructive-fill/20 dark:bg-destructive-fill/60 dark:focus-visible:ring-destructive-fill/40 [a&]:hover:bg-destructive-fill/90",
        outline:
          "border-border text-foreground [a&]:hover:bg-accent [a&]:hover:text-accent-foreground",
        ghost: "[a&]:hover:bg-accent [a&]:hover:text-accent-foreground",
        link: "text-primary underline-offset-4 [a&]:hover:underline",
        // Semantic tints shared by the app's status wrappers (StatusBadge,
        // PromptStatusBadge, ...), with explicit dark treatments: solid tints
        // read as blocks on a dark surface, so dark uses translucent fills.
        success:
          "bg-emerald-100 text-emerald-800 dark:bg-emerald-500/10 dark:text-emerald-300",
        warning:
          "bg-amber-100 text-amber-800 dark:bg-amber-500/10 dark:text-amber-300",
        danger: "bg-red-100 text-red-800 dark:bg-red-500/10 dark:text-red-300",
        info: "bg-blue-100 text-blue-700 dark:bg-blue-500/10 dark:text-blue-300",
        muted: "bg-muted text-muted-foreground",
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
