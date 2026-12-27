"use client"

import * as React from "react"

import { useOverflows } from "@/hooks/useOverflows"
import { cn } from "@/lib/utils"

// On a phone a table scrolls sideways inside its own box, never the page, and
// its first column stays in view while the rest scroll under it, at a width
// that keeps a name readable rather than squeezing it to a word a line
// (#2463). A first column holding only a checkbox keeps its own width.
const PHONE_FIRST_COLUMN =
  "max-md:first:sticky max-md:first:left-0 max-md:first:z-[1] max-md:first:bg-inherit max-md:first:min-w-[9rem] max-md:first:has-[[role=checkbox]]:min-w-0"

function Table({
  className,
  scrolls = true,
  ...props
}: React.ComponentProps<"table"> & {
  /** Off for a table that only draws the columns it has room for. Its headings then stay in view. */
  scrolls?: boolean
}) {
  const box = React.useRef<HTMLDivElement>(null)
  const slides = useOverflows(box, scrolls)
  return (
    <div
      ref={box}
      data-slot="table-container"
      data-scrolls={scrolls}
      // The arrow keys reach what is past the edge, where there is any.
      {...(slides && { tabIndex: 0, role: "region", "aria-label": "Table, scrolls sideways" })}
      className={cn("group/table relative w-full outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring", scrolls && "overflow-x-auto")}
    >
      <table
        data-slot="table"
        className={cn("w-full caption-bottom text-sm", className)}
        {...props}
      />
    </div>
  )
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn("[&_tr]:border-b group-data-[scrolls=false]/table:[&_tr]:border-b-0", className)}
      {...props}
    />
  )
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={cn("[&_tr:last-child]:border-0", className)}
      {...props}
    />
  )
}

function TableFooter({ className, ...props }: React.ComponentProps<"tfoot">) {
  return (
    <tfoot
      data-slot="table-footer"
      className={cn(
        "border-t bg-muted font-medium [&>tr]:bg-muted [&>tr]:last:border-b-0",
        className
      )}
      {...props}
    />
  )
}

function TableRow({ className, ...props }: React.ComponentProps<"tr">) {
  return (
    <tr
      data-slot="table-row"
      className={cn(
        "border-b bg-card hover:bg-accent data-[state=selected]:bg-selected",
        className
      )}
      {...props}
    />
  )
}

function TableHead({ className, ...props }: React.ComponentProps<"th">) {
  return (
    <th
      data-slot="table-head"
      className={cn(
        "h-9 bg-inherit px-2.5 text-left align-middle text-xs font-medium whitespace-nowrap text-muted-foreground group-data-[scrolls=false]/table:sticky group-data-[scrolls=false]/table:pinned-top group-data-[scrolls=false]/table:z-[2] group-data-[scrolls=false]/table:shadow-[inset_0_-1px_0_var(--color-border)] [&:has([role=checkbox])]:pr-0 [&>[role=checkbox]]:translate-y-[2px]",
        PHONE_FIRST_COLUMN,
        className
      )}
      {...props}
    />
  )
}

function TableCell({ className, ...props }: React.ComponentProps<"td">) {
  return (
    <td
      data-slot="table-cell"
      className={cn(
        "h-9.5 px-2.5 py-1 align-middle whitespace-nowrap [&:has([role=checkbox])]:pr-0 [&>[role=checkbox]]:translate-y-[2px]",
        PHONE_FIRST_COLUMN,
        className
      )}
      {...props}
    />
  )
}

function TableCaption({
  className,
  ...props
}: React.ComponentProps<"caption">) {
  return (
    <caption
      data-slot="table-caption"
      className={cn("mt-4 text-sm text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Table,
  TableHeader,
  TableBody,
  TableFooter,
  TableHead,
  TableRow,
  TableCell,
  TableCaption,
}
