<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { querystring } from "svelte-spa-router";
  import { CircleAlert } from "@lucide/svelte";
  import { provideManagerSession } from "$lib/managerSession.svelte";
  import { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import { guardLeave } from "$lib/leaveGuard";
  import { stateLabel } from "$lib/i18n/states.js";
  import SettingsCard from "../components/manager/SettingsCard.svelte";
  import { connectionState, themeName, themeMode, themes, type ThemeMode } from "../stores/theme";
  import { versionInfo } from "../stores/api";
  import { showCapabilityTags } from "../stores/modelDisplay";
  import { showGenerationStats } from "../stores/generationStats";
  import { incognito } from "../stores/incognito";
  import { t, getLocale, setLocale, type Locale } from "$lib/i18n/index.svelte.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import * as Switch from "$lib/components/ui/switch/index.js";
  import * as Label from "$lib/components/ui/label/index.js";

  const modes = $derived<{ value: ThemeMode; label: string }[]>([
    { value: "light", label: t("settings.light") },
    { value: "dark", label: t("settings.dark") },
    { value: "system", label: t("settings.system") },
  ]);

  let themeLabel = $derived(t(`theme.${$themeName}`) ?? t("theme.default"));
  let modeLabel = $derived(modes.find((m) => m.value === $themeMode)?.label ?? t("settings.system"));

  const m = new SettingsStore();
  provideManagerSession(m);
  onMount(() => m.mount());

  const unsaved = $derived(!!m.response && (m.dirty || m.startupDirty || m.dirtyPart.models || m.dirtyPart.router));
  const mayDiscard = () => !unsaved || confirm(t("modeleditor.discard_unsaved_changes"));
  onMount(() => {
    const release = guardLeave((hash) => /^#\/settings(\?|$)/.test(hash) || mayDiscard());
    const unload = (event: BeforeUnloadEvent) => { if (unsaved) event.preventDefault(); };
    window.addEventListener("beforeunload", unload);
    return () => {
      release();
      window.removeEventListener("beforeunload", unload);
    };
  });

  const sections = [
    ["general", "settings.general"],
    ["memory", "settings.memory_disks"],
    ["models", "modelscard.models"],
    ["router", "settings.router_gpus"],
    ["storage", "storagepanel.storage"],
    ["backups", "settings.backups"],
    ["startup", "startupflags.startup_flags"],
    ["advanced", "settingscard.advanced"],
  ] as const;
  const requested = $derived(new URLSearchParams($querystring).get("section"));
  const section = $derived(sections.find(([id]) => id === requested)?.[0] ?? "general");
  const shared = $derived({ dirty: m.dirty, error: m.invalid || (m.scope === "settings" && m.error) });
  const marks = $derived({
    general: { dirty: false, error: false },
    memory: shared,
    advanced: shared,
    models: { dirty: m.dirtyPart.models, error: m.invalidPart.models || (m.scope === "models" && m.error) },
    router: {
      dirty: m.dirtyPart.router,
      error: m.invalidPart.router || m.hasGpuError || (m.scope === "router" && m.error),
    },
    storage: { dirty: false, error: m.storageError || m.storageTask?.error || m.storageDevices.some((device) => device.error) },
    backups: { dirty: false, error: m.backupsError },
    startup: {
      dirty: m.startupDirty,
      error: m.startupInvalid || (m.scope === "startup" && m.error) || m.response?.extraListeners?.some((listener) => !listener.open),
    },
  });
  let nav: HTMLElement;
  let pane: HTMLDivElement;
  $effect(() => {
    const current = section;
    untrack(() => m.openSection(current));
    pane.scrollTop = 0;
    m.confirming = false;
    m.confirmingPart = "";
    nav.querySelector(`#settings-${section}`)?.scrollIntoView({ block: "nearest", inline: "nearest" });
  });
</script>

<div class="flex h-full min-w-0 flex-col gap-3 lg:flex-row lg:gap-5">
  <nav bind:this={nav} aria-label={t("settings.title")}
    class="flex shrink-0 gap-1 overflow-auto border-b pb-2 lg:w-56 lg:flex-col lg:border-r lg:border-b-0 lg:pr-3">
    {#each sections as [id, label] (id)}
      <a id={"settings-" + id} href={id === "general" ? "#/settings" : "#/settings?section=" + id}
        aria-current={section === id ? "page" : undefined}
        class="relative flex shrink-0 scroll-mx-1 items-center gap-2 rounded-md px-3 py-2 text-sm whitespace-nowrap hover:bg-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring aria-[current=page]:bg-accent aria-[current=page]:font-semibold">
        {t(label)}
        {#if m.response && marks[id].dirty}
          <span aria-hidden="true" class="size-2 shrink-0 rounded-full bg-foreground" title={t("settingscard.unsaved_changes")}></span>
          <span class="sr-only">{t("settingscard.unsaved_changes")}</span>
        {/if}
        {#if m.response && (marks[id].error || m.refreshErrors[id])}
          <span aria-hidden="true" title={t("settings.error")}><CircleAlert class="size-4 shrink-0 text-destructive" aria-hidden="true" /></span>
          <span class="sr-only">{t("settings.error")}</span>
        {/if}
      </a>
    {/each}
  </nav>
  <div bind:this={pane} role="region" aria-labelledby={"settings-" + section}
    class="min-h-0 min-w-0 flex-1 scroll-pb-24 overflow-auto wrap-anywhere">
    {#if section === "general"}
      {@render general()}
    {:else}
      <SettingsCard {m} {mayDiscard} {section} />
    {/if}
  </div>
</div>

{#snippet general()}
  <div class="@container space-y-3">
  <div class="grid gap-3 @2xl:grid-cols-2">
  <div class="rounded-lg border p-4 space-y-3">
    <h4 class="pb-0 text-sm font-semibold text-muted-foreground">{t("settings.appearance")}</h4>
    <div class="flex items-center justify-between gap-4">
      <span class="text-sm">{t("settings.theme")}</span>
      <Select.Root
        type="single"
        value={$themeName}
        onValueChange={(v) => v && themeName.set(v as typeof $themeName)}
      >
        <Select.Trigger aria-label={t("settings.theme")} class="w-40">{themeLabel}</Select.Trigger>
        <Select.Content>
          {#each themes as theme (theme.value)}
            <Select.Item value={theme.value}>{t(`theme.${theme.value}`)}</Select.Item>
          {/each}
        </Select.Content>
      </Select.Root>
    </div>
    <div class="flex items-center justify-between gap-4">
      <span class="text-sm">{t("settings.mode")}</span>
      <Select.Root
        type="single"
        value={$themeMode}
        onValueChange={(v) => v && themeMode.set(v as ThemeMode)}
      >
        <Select.Trigger aria-label={t("settings.mode")} class="w-40">{modeLabel}</Select.Trigger>
        <Select.Content>
          {#each modes as mode (mode.value)}
            <Select.Item value={mode.value}>{mode.label}</Select.Item>
          {/each}
        </Select.Content>
      </Select.Root>
    </div>
    <div class="flex items-center justify-between gap-4">
      <span class="text-sm">{t("settings.language")}</span>
      <Select.Root
        type="single"
        value={getLocale()}
        onValueChange={(v) => v && setLocale(v as Locale)}
      >
        <Select.Trigger aria-label={t("settings.language")} class="w-40">
          {t(getLocale() === "en" ? "settings.english" : "settings.spanish")}
        </Select.Trigger>
        <Select.Content>
          <Select.Item value="en">{t("settings.english")}</Select.Item>
          <Select.Item value="es">{t("settings.spanish")}</Select.Item>
        </Select.Content>
      </Select.Root>
    </div>
  </div>

  <div class="rounded-lg border p-4 space-y-2">
    <h4 class="pb-0 text-sm font-semibold text-muted-foreground">{t("settings.build_information")}</h4>
    <dl class="text-sm space-y-1">
      <div class="flex justify-between gap-4">
        <dt class="text-muted-foreground">{t("settings.event_stream")}</dt>
        <dd class="font-medium">{stateLabel($connectionState ?? "unknown")}</dd>
      </div>
      <div class="flex justify-between gap-4">
        <dt class="text-muted-foreground">{t("settings.version")}</dt>
        <dd class="font-medium">{$versionInfo?.version ?? t("common.unknown")}</dd>
      </div>
      <div class="flex justify-between gap-4">
        <dt class="text-muted-foreground">{t("settings.commit_hash")}</dt>
        <dd class="font-medium">{$versionInfo?.commit?.substring(0, 7) ?? t("common.unknown")}</dd>
      </div>
      <div class="flex justify-between gap-4">
        <dt class="text-muted-foreground">{t("settings.build_date")}</dt>
        <dd class="font-medium">{$versionInfo?.build_date ?? t("common.unknown")}</dd>
      </div>
    </dl>
  </div>
  </div>
  <div class="grid gap-3 @2xl:grid-cols-3">
  <div class="rounded-lg border p-4 space-y-3">
    <h4 class="pb-0 text-sm font-semibold text-muted-foreground">{t("settings.models_page")}</h4>
    <div class="flex items-start justify-between gap-4">
      <div>
        <Label.Root for="show-capability-tags" class="text-sm">{t("settings.show_capability_tags")}</Label.Root>
        <p class="text-muted-foreground text-xs">
          {t("settings.show_capability_tags_desc")}
        </p>
      </div>
      <Switch.Root
        id="show-capability-tags"
        checked={$showCapabilityTags}
        onCheckedChange={(v) => showCapabilityTags.set(v)}
      />
    </div>
  </div>

  <div class="rounded-lg border p-4 space-y-3">
    <h4 class="pb-0 text-sm font-semibold text-muted-foreground">{t("settings.chat")}</h4>
    <div class="flex items-start justify-between gap-4">
      <div>
        <Label.Root for="show-generation-stats" class="text-sm">{t("settings.show_generation_stats")}</Label.Root>
        <p class="text-muted-foreground text-xs">
          {t("settings.show_generation_stats_desc")}
        </p>
      </div>
      <Switch.Root
        id="show-generation-stats"
        checked={$showGenerationStats}
        onCheckedChange={(v) => showGenerationStats.set(v)}
      />
    </div>
  </div>

  <div class="rounded-lg border p-4 space-y-3">
    <h4 class="pb-0 text-sm font-semibold text-muted-foreground">{t("settings.privacy")}</h4>
    <div class="flex items-start justify-between gap-4">
      <div>
        <Label.Root for="incognito" class="text-sm">{t("settings.incognito")}</Label.Root>
        <p class="text-muted-foreground text-xs">
          {t("settings.incognito_desc")}
        </p>
      </div>
      <Switch.Root id="incognito" checked={$incognito} onCheckedChange={(v) => incognito.set(v)} />
    </div>
  </div>

  </div>
  </div>
{/snippet}
