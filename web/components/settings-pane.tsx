"use client"

import * as React from "react"

import { cn } from "@/lib/utils"

/**
 * One section of the settings, as the right side of the settings page
 * shows it: a title with what the section is for, then the settings in a
 * consistent column, then the button that saves them. The same parts as a
 * Card, so a section reads like one, without a frame of its own inside the
 * page's.
 *
 * Inside a pane, FormField stacks its label, control and hint on one spine;
 * SwitchField keeps its switch on a horizontal row at the card's edge.
 */
export const RowsContext = React.createContext(false)

export function Pane({ className, ...props }: React.ComponentProps<"section">) {
  return (
    <section
      data-slot="pane"
      className={cn(
        "relative flex min-w-0 flex-col gap-5",
        className
      )}
      {...props}
    />
  )
}

export function PaneHeader({ className, children, ...props }: React.ComponentProps<"header">) {
  const said = React.useContext(SaidAboveContext)
  const headerChildren = React.Children.toArray(children)
  const compact =
    said !== null &&
    headerChildren.length === 1 &&
    React.isValidElement<{ children?: React.ReactNode }>(headerChildren[0]) &&
    headerChildren[0].type === PaneTitle &&
    headerChildren[0].props.children === said
  return (
    <header
      data-slot="pane-header"
      className={cn(
        "grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 gap-y-1",
        compact && "gap-0",
        className
      )}
      {...props}
    >
      {children}
    </header>
  )
}

/**
 * A title already said above the pane (on a phone, the bar of the screen
 * names the section): a pane title that says the same is kept for screen
 * readers only.
 */
export const SaidAboveContext = React.createContext<string | null>(null)

export function PaneTitle({ className, children, ...props }: React.ComponentProps<"h2">) {
  const said = React.useContext(SaidAboveContext)
  return (
    <h2
      data-slot="pane-title"
      className={cn(
        "col-start-1 min-w-0 font-heading text-lg font-medium tracking-tight text-foreground",
        said !== null && children === said && "sr-only",
        className
      )}
      {...props}
    >
      {children}
    </h2>
  )
}

export function PaneDescription({ className, ...props }: React.ComponentProps<"p">) {
  return <p data-slot="pane-description" className={cn("col-start-1 min-w-0 text-sm text-muted-foreground max-w-2xl", className)} {...props} />
}

export function PaneAction({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="pane-action" className={cn("col-start-2 row-span-2 row-start-1 self-center", className)} {...props} />
}

export function PaneContent({
  className,
  surface = "plain",
  ...props
}: React.ComponentProps<"div"> & { surface?: "plain" | "card" }) {
  return (
    <RowsContext.Provider value={true}>
      <div
        data-slot="pane-content"
        className={cn(
          surface === "card"
            ? "grid min-w-0 gap-5 rounded-xl border border-border/70 bg-card p-5 sm:p-6"
            : "grid min-w-0 gap-5",
          className
        )}
        {...props}
      />
    </RowsContext.Provider>
  )
}

/** A heading over a few rows that belong together, as "Account" or "Language" on the reference. */
export function PaneGroup({ title, children, className }: { title: string; children: React.ReactNode; className?: string }) {
  return (
    <div className={cn("grid min-w-0 gap-5 border-t border-border/60 pt-5 first:border-t-0 first:pt-0", className)}>
      <h3 className="text-xs font-medium text-foreground/80">{title}</h3>
      {children}
    </div>
  )
}

export function PaneFooter({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="pane-footer"
      className={cn("flex flex-wrap items-center justify-start gap-2 pt-1", className)}
      {...props}
    />
  )
}
