"use client"

import { LogoMark } from "@/components/brand/logo"
import { Button } from "@/components/ui/button"
import { useI18n } from "@/lib/i18n"

// Shown instead of a blank page when a panel screen throws while rendering.
export default function PanelError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  const { t } = useI18n()
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-5 px-6 py-24 text-center">
      <div className="flex size-12 items-center justify-center rounded-xl border bg-card shadow-xs">
        <LogoMark className="size-6 text-muted-foreground" strokeWidth={1.5} />
      </div>
      <div className="grid gap-2">
        <h2 className="font-heading text-lg font-medium tracking-tight">{t("renderError.title")}</h2>
        <p className="max-w-md break-words font-mono text-xs leading-relaxed text-muted-foreground">{error.message}</p>
      </div>
      <Button variant="outline" className="transition-[background-color,color,border-color]" onClick={reset}>
        {t("common.retry")}
      </Button>
    </div>
  )
}
