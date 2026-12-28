"use client"

import Link from "next/link"
import { ArrowRightIcon } from "lucide-react"

import { Card, CardAction, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { docs } from "@/lib/docs"
import { useI18n } from "@/lib/i18n"

export default function DocsIndexPage() {
  const { locale } = useI18n()
  return (
    <div className="grid gap-4 px-4 sm:grid-cols-2 lg:px-6 xl:grid-cols-3">
      {docs.map((d) => (
        <Link key={d.slug} href={`/docs/${d.slug}/`} className="group h-full rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-ring">
          <Card className="h-full border border-transparent ring-0 hover:border-foreground/20 hover:bg-muted/40 transition-[background-color,border-color]">
            <CardHeader className="gap-3">
              <CardTitle className="text-lg leading-snug">{d.title[locale]}</CardTitle>
              <CardAction>
                <ArrowRightIcon className="size-4 text-muted-foreground transition-colors group-hover:text-foreground" />
              </CardAction>
              <CardDescription className="leading-relaxed">{d.summary[locale]}</CardDescription>
            </CardHeader>
          </Card>
        </Link>
      ))}
    </div>
  )
}
