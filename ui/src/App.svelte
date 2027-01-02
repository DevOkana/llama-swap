<script lang="ts">
  import { onMount } from "svelte";
  import { t, getLocale, setLocale, type Locale } from "$lib/i18n/index.svelte.js";
  import type { Component, ComponentType, SvelteComponent } from "svelte";
  import Router, { replace } from "svelte-spa-router";
  import { wrap } from "svelte-spa-router/wrap";
  import AppSidebar from "./components/AppSidebar.svelte";
  import RouteLoadingImpl from "./components/RouteLoading.svelte";
  import AlwaysMountedStub from "./routes/AlwaysMountedStub.svelte";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import * as Tooltip from "$lib/components/ui/tooltip/index.js";
  import { Separator } from "$lib/components/ui/separator/index.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { Check, ChevronDown, FlaskConical, Loader2, Lock } from "@lucide/svelte";
  import {
    activeProfile,
    checkPerformanceEnabled,
    enableAPIEvents,
    helpAgentEnabled,
    inflightRequestEntries,
    models,
    inferencePaused,
    profiles,
    setInferencePaused,
    setActiveProfile,
    pendingProfileSwitch,
    versionInfo,
  } from "./stores/api";
  import "$lib/leaveGuard";
  import { initScreenWidth } from "./stores/theme";
  import { currentRoute } from "./stores/route";
  import { selectedPlaygroundTab, playgroundTabs } from "./stores/playground";
  import { sidebarOpen, sidebarWidth } from "./stores/sidebar";
  import { pollPlacementWhileActive } from "./stores/manualPlacement";

  // svelte-spa-router's types predate Svelte 5 (loadingComponent wants the
  // old class-component ComponentType); the cast is safe since Router.svelte
  // just instantiates whatever component object it's given.
  const RouteLoading = RouteLoadingImpl as unknown as ComponentType<SvelteComponent>;

  let placementActivity = $derived(
    $inflightRequestEntries.length > 0 || $models.some((model) => model.state === "starting")
  );
  $effect(() => {
    if (!placementActivity) return;
    return pollPlacementWhileActive();
  });

  // Routes are lazy-loaded so their (and their dependencies') code isn't part
  // of the initial bundle; each becomes its own chunk fetched on first visit.
  // loadingComponent covers the (usually brief) fetch with a themed
  // placeholder instead of a blank/white flash.
  const routes = {
    "/": wrap({ asyncComponent: () => import("./routes/Activity.svelte"), loadingComponent: RouteLoading }),
    "/playground": AlwaysMountedStub,
    "/help": AlwaysMountedStub,
    "/models": wrap({ asyncComponent: () => import("./routes/ModelsDash.svelte"), loadingComponent: RouteLoading }),
    "/models/:id": wrap({ asyncComponent: () => import("./routes/ModelDetail.svelte"), loadingComponent: RouteLoading }),
    "/logs": wrap({ asyncComponent: () => import("./routes/LogViewer.svelte"), loadingComponent: RouteLoading }),
    "/activity": wrap({ asyncComponent: () => import("./routes/Activity.svelte"), loadingComponent: RouteLoading }),
    "/settings": wrap({ asyncComponent: () => import("./routes/Settings.svelte"), loadingComponent: RouteLoading }),
    "/performance": wrap({ asyncComponent: () => import("./routes/Performance.svelte"), loadingComponent: RouteLoading }),
    "/manager": wrap({ asyncComponent: () => import("./routes/ModelManager.svelte"), loadingComponent: RouteLoading }),
    "/hardware": wrap({ asyncComponent: () => import("./routes/Hardware.svelte"), loadingComponent: RouteLoading }),
    "/tailcat": wrap({ asyncComponent: () => import("./routes/Tailcat.svelte"), loadingComponent: RouteLoading }),
    "*": wrap({ asyncComponent: () => import("./routes/Activity.svelte"), loadingComponent: RouteLoading }),
  };

  const routeTitles: Record<string, string> = $derived({
    "/": t("app.route_activity"),
    "/playground": t("app.route_playground"),
    "/help": t("app.route_help"),
    "/models": t("app.route_models"),
    "/activity": t("app.route_activity"),
    "/logs": t("app.route_logs"),
    "/settings": t("app.route_settings"),
    "/performance": t("app.route_performance"),
    "/manager": t("app.route_manager"),
    "/hardware": t("app.route_hardware"),
    "/tailcat": t("app.route_tailcat"),
  });

  // The phone header is tight (sidebar button, title, profile picker), so the
  // Playground's tab picker there shows the tab name alone rather than the
  // full "Playground / Chat", which would truncate to nothing useful.
  let playgroundTabLabel = $derived(
    playgroundTabs.some((tab) => tab.id === $selectedPlaygroundTab)
      ? t(playgroundTabs.find((tab) => tab.id === $selectedPlaygroundTab)!.label)
      : t("app.route_playground")
  );

  let sectionTitle = $derived.by(() => {
    if ($currentRoute === "/playground") {
      const tab = playgroundTabs.find((t) => t.id === $selectedPlaygroundTab);
      return t("app.playground_title", { tab: tab ? t(tab.label) : "" });
    }
    if ($currentRoute.startsWith("/models/")) {
      const id = $currentRoute.slice("/models/".length);
      return id ? t("app.model_title", { model: decodeURIComponent(id) }) : t("app.route_models");
    }
    if ($currentRoute === "/models") {
      return t("app.route_models");
    }
    return routeTitles[$currentRoute] ?? t("app.route_activity");
  });

  // While inference is locked a banner is fixed across the top of the window.
  // --banner-h pushes the layout, including the fixed sidebar, down by its
  // height; it is 0px otherwise.
  let bannerHeight = $derived($inferencePaused ? "2.25rem" : "0px");
  let resuming = $state(false);

  async function handleResume(): Promise<void> {
    resuming = true;
    try {
      await setInferencePaused(false);
    } catch (error) {
      console.error(error);
    } finally {
      resuming = false;
    }
  }

  const noProfileValue = "__none__";

  async function handleProfileChange(value: string): Promise<void> {
    try {
      await setActiveProfile(value === noProfileValue ? null : value);
    } catch (error) {
      console.error(error);
    }
  }

  function handleRouteLoaded(event: { detail: { route: string | RegExp; location?: string } }) {
    const route = event.detail.route;
    // Prefer the actual URL path so parameterised routes (e.g. /models/:id)
    // are reflected accurately in currentRoute for sidebar highlighting.
    const loc = event.detail.location;
    currentRoute.set(loc ?? (typeof route === "string" ? route : "/"));
  }

  // Playground and Help are always mounted (rather than routed) so they keep
  // their state when the user navigates away -- a chat that is still streaming
  // survives a look at the logs. Both are still lazy-loaded on app start so
  // their dependencies (chat markdown/KaTeX/highlight.js rendering) don't
  // block the initial page load.
  let PlaygroundComponent = $state<Component | null>(null);
  let HelpComponent = $state<Component | null>(null);

  // helpagent.disable in the config hides Help; a bookmarked /help goes home.
  $effect(() => {
    if (!$helpAgentEnabled && $currentRoute === "/help") replace("/");
  });

  onMount(() => {
    const cleanupScreenWidth = initScreenWidth();
    enableAPIEvents(true);
    checkPerformanceEnabled();
    import("./routes/Playground.svelte").then((m) => {
      PlaygroundComponent = m.default;
    });
    import("./routes/Help.svelte").then((m) => {
      HelpComponent = m.default;
    });

    return () => {
      cleanupScreenWidth();
      enableAPIEvents(false);
    };
  });
</script>

<Tooltip.Provider>
  {#if $inferencePaused}
    <div
      role="status"
      class="bg-warning text-black fixed inset-x-0 top-0 z-30 flex h-9 items-center justify-center gap-2 px-4 text-sm font-medium"
    >
      <Lock class="size-4 shrink-0" />
      <span class="truncate">
        {t("inference.is_paused")}
      </span>
      <span class="hidden sm:inline">
        {t("inference.requests_rejected_until_resume")}
      </span>
      <button
        type="button"
        class="ml-1 flex h-6 shrink-0 items-center gap-1 rounded-md border border-black/30 bg-white/80 px-2 text-xs font-medium text-black hover:bg-white disabled:opacity-60"
        onclick={handleResume}
        disabled={resuming}
      >
        {#if resuming}
          <Loader2 class="size-3 animate-spin" />
        {:else}
          <Lock class="size-3" />
        {/if}
        {t("inference.resume")}
      </button>
    </div>
  {/if}
  <Sidebar.Provider
    class="pt-(--banner-h)"
    style="--banner-h: {bannerHeight};"
    open={$sidebarOpen}
    onOpenChange={(v) => sidebarOpen.set(v)}
    width={$sidebarWidth}
    onWidthChange={(w) => sidebarWidth.set(w)}
  >
    <AppSidebar />
    <Sidebar.Inset class="h-[calc(100vh-var(--banner-h))] min-w-0 overflow-hidden">
      <header
        class="bg-background sticky top-0 z-10 flex h-14 shrink-0 items-center gap-2 border-b px-4"
      >
        <Sidebar.Trigger class="-ml-1" />
        <Separator orientation="vertical" class="mr-2 !h-4" />
        {#if $currentRoute === "/playground"}
          <!-- Phones hide the Playground's tab strip so the full height goes to
               the tab itself, so the header title doubles as the tab picker
               there. Wider screens keep the strip and a plain title. -->
          <DropdownMenu.Root>
            <DropdownMenu.Trigger
              class="hover:bg-muted -mx-1 flex min-w-0 items-center gap-1 rounded-md px-1 py-1 sm:hidden"
              aria-label={t("inference.switch_playground_tab")}
            >
              <span class="truncate text-sm font-semibold">{playgroundTabLabel}</span>
              <ChevronDown class="text-muted-foreground size-4 shrink-0" />
            </DropdownMenu.Trigger>
            <DropdownMenu.Content align="start" class="min-w-44">
              {#each playgroundTabs as tab (tab.id)}
                <DropdownMenu.Item class="gap-2 py-2 text-base" onSelect={() => selectedPlaygroundTab.set(tab.id)}>
                  <Check
                    class="size-4 {$selectedPlaygroundTab === tab.id ? '' : 'invisible'}"
                  />
                  {t(tab.label)}
                </DropdownMenu.Item>
              {/each}
            </DropdownMenu.Content>
          </DropdownMenu.Root>
          <h2 class="hidden truncate pb-0 text-sm font-semibold sm:block">{sectionTitle}</h2>
        {:else}
          <h2 class="truncate pb-0 text-sm font-semibold">{sectionTitle}</h2>
          {#if $currentRoute === "/performance"}
            <a
              href="https://github.com/mostlygeek/llama-swap/discussions/771"
              target="_blank"
              rel="noopener noreferrer"
              title={t("performance.experimental")}
              class="ml-auto inline-flex shrink-0 items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-xs font-medium text-amber-700 hover:bg-amber-500/20 dark:text-amber-400"
            >
              <FlaskConical class="size-3.5" aria-label={t("app.experimental")} />
              <!-- icon only on the narrowest screens, so the profile selector fits -->
              <span class="hidden min-[400px]:inline"
                >{t("app.experimental")}<span class="hidden sm:inline">, {t("share.feedback")}</span></span
              >
            </a>
          {/if}
        {/if}
        <div class="ml-auto flex items-center gap-3">
          {#if $profiles.length > 0}
            <div class="flex items-center gap-2">
              <span class="text-muted-foreground hidden text-xs sm:inline">{t("sidebar.profile")}</span>
              <Select.Root
                type="single"
                value={$activeProfile ?? noProfileValue}
                onValueChange={(value) => value && void handleProfileChange(value)}
              >
                <Select.Trigger
                  class="w-40"
                  aria-label={t("profile.active")}
                  disabled={$pendingProfileSwitch !== undefined}
                >
                  {$activeProfile ?? t("common.none")}
                </Select.Trigger>
                <Select.Content>
                  <Select.Item value={noProfileValue}>{t("common.none")}</Select.Item>
                  {#each $profiles as profile (profile.id)}
                    <Select.Item value={profile.id}>{profile.id}</Select.Item>
                  {/each}
                </Select.Content>
              </Select.Root>
            </div>
          {/if}
          <select
            aria-label={t("settings.language")}
            class="bg-background text-foreground max-w-20 rounded border px-1 py-1 text-xs"
            value={getLocale()}
            onchange={(event) => setLocale(event.currentTarget.value as Locale)}
          >
            <option value="en">English</option>
            <option value="es">Español</option>
          </select>
          {#if $versionInfo.version !== "unknown"}
            <a
              href="#/settings"
              class="text-muted-foreground hover:text-foreground shrink-0 font-mono text-xs"
              title={`${$versionInfo.version} (${$versionInfo.commit.substring(0, 7)}) · ${$versionInfo.build_date}`}
              >{$versionInfo.version}</a
            >
          {/if}
        </div>
      </header>

      <main class="relative min-h-0 flex-1 overflow-auto p-2 sm:p-4">
        <div class="h-full" class:hidden={$currentRoute !== "/playground"}>
          {#if PlaygroundComponent}
            <PlaygroundComponent />
          {:else}
            <RouteLoading />
          {/if}
        </div>
        {#if $helpAgentEnabled}
          <div class="contents">
            {#if HelpComponent}
              <HelpComponent />
            {:else}
              <RouteLoading />
            {/if}
          </div>
        {/if}
        <div class="h-full" class:hidden={$currentRoute === "/playground" || $currentRoute === "/help"}>
          <Router {routes} on:routeLoaded={handleRouteLoaded} />
        </div>
      </main>
    </Sidebar.Inset>
  </Sidebar.Provider>
</Tooltip.Provider>
