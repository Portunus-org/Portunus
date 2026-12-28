"use client"

import Link from "next/link"

import { LogoMark } from "@/components/brand/logo"
import { Button } from "@/components/ui/button"
import { useI18n } from "@/lib/i18n"

export default function NotFound() {
  const { t } = useI18n()
  return (
    <main className="flex min-h-svh flex-col items-center justify-center gap-6 bg-muted/40 p-6 text-center">
      <div className="flex size-12 items-center justify-center rounded-xl border bg-card shadow-xs">
        <LogoMark className="size-6 text-muted-foreground" strokeWidth={1.5} />
      </div>
      <div className="grid gap-2">
        <h1 className="font-heading text-2xl font-medium tracking-tight text-balance">{t("notFound.title")}</h1>
        <p className="max-w-md text-sm leading-relaxed text-muted-foreground">{t("notFound.text")}</p>
      </div>
      <Button asChild variant="outline" className="transition-[background-color,color,border-color]">
        <Link href="/">{t("notFound.back")}</Link>
      </Button>
    </main>
  )
}
