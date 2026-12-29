"use client"

import Link from "next/link"
import { useTheme } from "next-themes"
import * as React from "react"
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  CircleHelpIcon,
  CircleUserRoundIcon,
  LanguagesIcon,
  LogOutIcon,
  PaletteIcon,
  SettingsIcon,
} from "lucide-react"

import { updateChecked } from "@/components/update-card"
import { Avatar, AvatarFallback } from "@/components/ui/avatar"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem, useSidebar } from "@/components/ui/sidebar"
import { useIsMobile } from "@/hooks/use-mobile"
import { useI18n } from "@/lib/i18n"
import { localeCodes, localeNames, type Locale } from "@/lib/messages"
import { useSession } from "@/lib/session"
import { api } from "@/lib/api"
import { useSettingsWindow } from "@/lib/settings-dialog"
import { useResource } from "@/lib/use-resource"

export function NavUser() {
  const { setOpenMobile } = useSidebar()
  const isMobile = useIsMobile()
  // On a phone the theme and the language are screens of the menu itself:
  // there is no room beside it for a submenu, and a list of languages may
  // grow long. Closing the menu goes back to its first screen.
  const [screen, setScreen] = React.useState<"theme" | "language" | null>(null)
  const win = useSettingsWindow()
  // On a phone the menu is a panel of its own over the page: it is put
  // away, so that the window is the only thing open.
  const openSettings = (section?: string) => {
    setOpenMobile(false)
    win.openSettings(section)
  }
  // A newer release is marked on the gear, the way to where it is installed.
  const { data: update, reload: reloadUpdate } = useResource(api.update, 30 * 60 * 1000)
  React.useEffect(() => {
    window.addEventListener(updateChecked, reloadUpdate)
    return () => window.removeEventListener(updateChecked, reloadUpdate)
  }, [reloadUpdate])
  const { user, logout } = useSession()
  const { t, locale, setLocale } = useI18n()
  const gearLabel = update?.available ? `${t("nav.settings")}: ${t("update.tooltip").toLowerCase()}` : t("nav.settings")
  const { theme, setTheme } = useTheme()
  const initials = user.username.slice(0, 2).toUpperCase()

  const identity = (
    <>
      <Avatar>
        <AvatarFallback>{initials}</AvatarFallback>
      </Avatar>
      <div className="grid min-w-0 flex-1 text-left text-sm leading-tight">
        <span className="truncate font-medium">{user.username}</span>
        <span className="truncate text-xs text-muted-foreground">{t(`role.${user.role}`)}</span>
      </div>
    </>
  )

  const themes = (
    <DropdownMenuRadioGroup value={theme} onValueChange={setTheme}>
      <DropdownMenuRadioItem value="system">{t("nav.theme.system")}</DropdownMenuRadioItem>
      <DropdownMenuRadioItem value="light">{t("nav.theme.light")}</DropdownMenuRadioItem>
      <DropdownMenuRadioItem value="dark">{t("nav.theme.dark")}</DropdownMenuRadioItem>
    </DropdownMenuRadioGroup>
  )
  const languages = (
    <DropdownMenuRadioGroup value={locale} onValueChange={(v) => setLocale(v as Locale)}>
      {localeCodes.map((l) => (
        <DropdownMenuRadioItem key={l} value={l}>
          {localeNames[l]}
        </DropdownMenuRadioItem>
      ))}
    </DropdownMenuRadioGroup>
  )

  return (
    <SidebarMenu>
      {/* The name is the whole row, the gear included, so the row lights up
          as one under the pointer; the gear lies on top of its right end and
          lights up alone when the pointer is on it. */}
      <SidebarMenuItem className="relative">
        {/* Not modal: with the menu open, a press on the gear opens the
            settings at once instead of only closing the menu. */}
        <DropdownMenu modal={false} onOpenChange={(open) => !open && setScreen(null)}>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              className="pr-12 transition-[background-color,color,border-color] data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              {identity}
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-56 rounded-lg"
            side="top"
            align="start"
            sideOffset={4}
          >
            {isMobile && screen ? (
              <div key={screen} className="motion-safe:animate-in motion-safe:fade-in-0 motion-safe:slide-in-from-right-2 motion-safe:duration-200">
                <DropdownMenuItem
                  onSelect={(e) => {
                    e.preventDefault()
                    setScreen(null)
                  }}
                >
                  <ChevronLeftIcon />
                  {t(screen === "theme" ? "nav.theme" : "nav.language")}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <ScrollArea className="[&_[data-slot=scroll-area-viewport]]:max-h-72 [&_[data-slot=scroll-area-viewport]>div]:block!">
                  {screen === "theme" ? themes : languages}
                </ScrollArea>
              </div>
            ) : (
              <>
              <DropdownMenuLabel className="p-0 font-normal">
                <div className="flex items-center gap-2 px-1 py-1.5 text-left text-sm">{identity}</div>
              </DropdownMenuLabel>
              <DropdownMenuSeparator />
              <DropdownMenuGroup>
                <DropdownMenuItem asChild>
                  <Link href="/account/">
                    <CircleUserRoundIcon />
                    {t("nav.account")}
                  </Link>
                </DropdownMenuItem>
                {isMobile ? (
                  <>
                    {(
                      [
                        ["theme", PaletteIcon, t("nav.theme"), t(`nav.theme.${(theme ?? "system") as "system" | "light" | "dark"}`)],
                        ["language", LanguagesIcon, t("nav.language"), localeNames[locale]],
                      ] as const
                    ).map(([to, Icon, name, current]) => (
                      <DropdownMenuItem
                        key={to}
                        onSelect={(e) => {
                          e.preventDefault()
                          setScreen(to)
                        }}
                      >
                        <Icon />
                        {name}
                        <span className="ml-auto text-muted-foreground">{current}</span>
                        <ChevronRightIcon className="text-muted-foreground" />
                      </DropdownMenuItem>
                    ))}
                  </>
                ) : (
                  <>
                    <DropdownMenuSub>
                      <DropdownMenuSubTrigger>
                        <PaletteIcon />
                        {t("nav.theme")}
                      </DropdownMenuSubTrigger>
                      <DropdownMenuSubContent>{themes}</DropdownMenuSubContent>
                    </DropdownMenuSub>
                    <DropdownMenuSub>
                      <DropdownMenuSubTrigger>
                        <LanguagesIcon />
                        {t("nav.language")}
                      </DropdownMenuSubTrigger>
                      <DropdownMenuSubContent>{languages}</DropdownMenuSubContent>
                    </DropdownMenuSub>
                  </>
                )}
              </DropdownMenuGroup>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={() => openSettings()}>
                <SettingsIcon />
                {t("nav.settings")}
              </DropdownMenuItem>
              {/* The documentation is help to turn to, not a page of the work. */}
              <DropdownMenuItem asChild>
                <Link href="/docs/">
                  <CircleHelpIcon />
                  {t("nav.help")}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={() => logout()}>
                <LogOutIcon />
                {t("nav.signOut")}
              </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon-sm"
              className="absolute inset-y-0 right-2 my-auto size-8 text-sidebar-foreground transition-[background-color,color,border-color] hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring active:bg-sidebar-accent dark:hover:bg-sidebar-accent"
              aria-label={gearLabel}
              onClick={() => openSettings(update?.available ? "updates" : undefined)}
            >
              <SettingsIcon />
              {update?.available && <span className="absolute -top-0.5 -right-0.5 size-2 rounded-full bg-primary ring-2 ring-sidebar" />}
            </Button>
          </TooltipTrigger>
          <TooltipContent side="top">{gearLabel}</TooltipContent>
        </Tooltip>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
