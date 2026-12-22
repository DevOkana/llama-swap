<script lang="ts">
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
</script>

<div class="p-2">
  <div class="mt-4 mb-4">
    <h3 class="text-lg font-semibold">{t("settings.title")}</h3>
  </div>

  <!-- Small cards in a row, the model manager below at full width. -->
  <div class="grid gap-4">
  <div class="grid items-start gap-4 sm:grid-cols-2 xl:grid-cols-4">
  <div class="rounded-lg border p-4 space-y-3">
    <h4 class="text-sm font-semibold text-muted-foreground">{t("settings.appearance")}</h4>
    <div class="flex items-center justify-between gap-4">
      <span class="text-sm">{t("settings.theme")}</span>
      <Select.Root
        type="single"
        value={$themeName}
        onValueChange={(v) => v && themeName.set(v as typeof $themeName)}
      >
        <Select.Trigger class="w-40">{themeLabel}</Select.Trigger>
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
        <Select.Trigger class="w-40">{modeLabel}</Select.Trigger>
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
        <Select.Trigger class="w-40">
          {getLocale() === "en" ? "English" : "Español"}
        </Select.Trigger>
        <Select.Content>
          <Select.Item value="en">English</Select.Item>
          <Select.Item value="es">Español</Select.Item>
        </Select.Content>
      </Select.Root>
    </div>
    </div>

  <div class="rounded-lg border p-4 space-y-3">
    <h4 class="text-sm font-semibold text-muted-foreground">{t("settings.models_page")}</h4>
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
    <h4 class="text-sm font-semibold text-muted-foreground">{t("settings.chat")}</h4>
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

  <div class="rounded-lg border p-4 space-y-3 max-w-md mb-4">
    <h4 class="text-sm font-semibold text-muted-foreground">{t("settings.privacy")}</h4>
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

  <div class="rounded-lg border p-4 space-y-2 max-w-md">
    <h4 class="text-sm font-semibold text-muted-foreground">{t("settings.build_information")}</h4>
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
  <SettingsCard />
  </div>
</div>
