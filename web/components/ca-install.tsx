"use client"

import * as React from "react"
import { DownloadIcon } from "lucide-react"

import { QR } from "@/components/clients/client-drawer"
import { CopyButton } from "@/components/copy-button"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, type CAInfo } from "@/lib/api"
import { formatDate } from "@/lib/format"
import { useI18n } from "@/lib/i18n"

const platforms = [
  ["ios", "ca.ios", "ca.iosSteps", null],
  ["android", "ca.android", "ca.androidSteps", "ca.androidNote"],
  ["windows", "ca.windows", "ca.windowsSteps", null],
  ["macos", "ca.macos", "ca.macosSteps", null],
] as const

/**
 * Everything needed to install the panel's CA on devices: downloads, a QR
 * code for phones, the fingerprint to compare, and per-platform steps.
 */
export function CAInstall({ compact = false }: { compact?: boolean }) {
  const { t, locale } = useI18n()
  const [ca, setCa] = React.useState<CAInfo | null>(null)

  React.useEffect(() => {
    api.ca().then(setCa, () => {})
  }, [])

  return (
    <div className="grid min-w-0 gap-5 text-sm">
      {!compact && <p className="text-muted-foreground">{t("ca.lead")}</p>}
      <div className="flex min-w-0 flex-col gap-5 sm:flex-row sm:items-start">
        {ca?.downloadQr && (
          <div className="grid shrink-0 justify-items-center gap-2 text-center">
            <QR svg={ca.downloadQr} label={t("ca.qr")} className="max-w-40" />
            <span className="max-w-40 text-xs text-muted-foreground">{t("ca.qr")}</span>
          </div>
        )}
        <div className="grid min-w-0 flex-1 gap-4">
          <div className="flex flex-wrap gap-2" data-setting="ca-download">
            <Button asChild variant="outline" size="sm">
              <a href={api.caCertificateUrl("pem")} download>
                <DownloadIcon />
                {t("ca.download")}
              </a>
            </Button>
            <Button asChild variant="outline" size="sm">
              <a href={api.caCertificateUrl("der")} download>
                <DownloadIcon />
                {t("ca.downloadDer")}
              </a>
            </Button>
          </div>
          {/* The code leads to the subscription listener, the only door of the
              panel a phone can reach: without it there is nowhere to point. */}
          {ca && !ca.downloadQr && <p className="text-muted-foreground">{t("ca.qrOff")}</p>}
          {ca && (
            <div className="grid min-w-0 gap-1">
              <span className="break-words">{ca.subject}</span>
              <span className="text-muted-foreground">{t("ca.expires", { date: formatDate(ca.notAfter, locale) })}</span>
              <span className="text-muted-foreground" data-setting="ca-fingerprint">
                {t("ca.fingerprint")}
              </span>
              <span className="flex min-w-0 items-start gap-2 rounded-lg bg-muted/40 p-3">
                <code className="min-w-0 flex-1 font-mono text-xs break-all">{ca.fingerprint.match(/.{2}/g)?.join(":")}</code>
                <CopyButton value={ca.fingerprint} className="shrink-0 text-muted-foreground" />
              </span>
              <span className="text-xs text-muted-foreground">{t("ca.fingerprintHint")}</span>
            </div>
          )}
        </div>
      </div>
      <Tabs defaultValue="ios" className="gap-3">
        <TabsList className="inline-flex h-9 w-full items-center p-1 sm:w-fit">
          {platforms.map(([id, label]) => (
            <TabsTrigger key={id} value={id} className="h-7 flex-1 px-3 text-xs sm:flex-none sm:text-sm">
              {t(label)}
            </TabsTrigger>
          ))}
        </TabsList>
        {platforms.map(([id, , steps, note]) => (
          <TabsContent key={id} value={id} className="grid min-w-0 gap-3 pt-2">
            {/* One step per line of the message. */}
            <ol className="grid list-decimal gap-2 pl-5 text-sm leading-relaxed marker:text-muted-foreground">
              {t(steps)
                .split("\n")
                .map((step, i) => (
                  <li key={i} className="pl-1">
                    {step}
                  </li>
                ))}
            </ol>
            {note && <p className="text-muted-foreground">{t(note)}</p>}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  )
}
