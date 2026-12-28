"use client"

import * as React from "react"

import { CopyButton } from "@/components/copy-button"
import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area"
import { Skeleton } from "@/components/ui/skeleton"
import { Note } from "@/components/wizard"
import { api, errorText, type Node, type NodeJoin } from "@/lib/api"
import { useI18n } from "@/lib/i18n"

function Command({ label, hint, value }: { label: string; hint?: string; value: string }) {
  const clean = value.trim()
  return (
    <div className="grid min-w-0 gap-2">
      <span className="font-medium text-foreground">{label}</span>
      {hint && <span className="text-xs leading-relaxed text-muted-foreground">{hint}</span>}
      <div className="relative min-w-0 overflow-hidden rounded-lg border border-border bg-muted/60 dark:bg-zinc-950/70">
        <ScrollArea className="w-full min-w-0 [&_[data-slot=scroll-area-viewport]]:max-h-40">
          <pre className="p-3.5 pr-12 font-mono text-xs leading-relaxed text-foreground whitespace-pre-wrap break-words">
            {clean}
          </pre>
          <ScrollBar orientation="vertical" />
        </ScrollArea>
        <CopyButton
          value={clean}
          className="absolute top-2 right-2 bg-background/90 text-foreground shadow-xs hover:bg-background"
        />
      </div>
    </div>
  )
}

/**
 * What to run to start a node of ours: which ports to open, how to bring
 * the image over when it is a local build, and the command itself.
 */
export function JoinCommand({ node }: { node: Node }) {
  const { t } = useI18n()
  const [join, setJoin] = React.useState<NodeJoin | null>(null)
  const [error, setError] = React.useState<string | null>(null)

  React.useEffect(() => {
    api.nodeJoin(node.id).then(setJoin, (err) => setError(errorText(err, t)))
  }, [node.id, t])

  if (error) return <Note tone="error">{error}</Note>
  if (!join)
    return (
      <div className="grid gap-3">
        <Skeleton className="h-4 w-2/3" />
        <Skeleton className="h-24 w-full rounded-lg" />
      </div>
    )

  const hopIsUdp = join.hopProtocol === "hysteria2" && !!join.hopPort
  const tcpPorts = [join.agentPort, ...(join.hopPort && !hopIsUdp ? [join.hopPort] : [])].join(", ")
  return (
    <div className="grid gap-5 text-sm">
      <div className="grid gap-1 text-muted-foreground">
        <p>{hopIsUdp ? t("nodeWizard.run.firewallUdp", { tcp: tcpPorts, udp: String(join.hopPort) }) : t("nodeWizard.run.firewall", { ports: tcpPorts })}</p>
        {node.isEntry && <p>{t("nodeWizard.run.firewallEntry")}</p>}
      </div>
      {join.copyImage && <Command label={t("nodeWizard.run.copyImage")} hint={t("nodeWizard.run.copyImageHint")} value={join.copyImage} />}
      <Command
        label={t(join.copyImage ? "nodeWizard.run.commandNumbered" : "nodeWizard.run.command")}
        hint={t("nodeWizard.run.secret")}
        value={join.run}
      />
      <Command label={t("nodeWizard.run.docker")} hint={t("nodeWizard.run.dockerHint")} value={join.installDocker} />
    </div>
  )
}
