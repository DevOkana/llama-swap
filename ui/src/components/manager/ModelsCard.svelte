<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Input } from "$lib/components/ui/input";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import RoutingPartCard from "./RoutingPartCard.svelte";
  import SettingsGroups from "./SettingsGroups.svelte";
  let { m }: { m: SettingsStore } = $props();
  const globalTTL = $derived(m.routing?.globalTTL ?? 0);
  const globalText = $derived(globalTTL > 0 ? `${globalTTL} s` : t("modelscard.never_unload"));
</script>

<RoutingPartCard {m} part="models" title={m.routingDraft?.use === "capacity" ? t("modelscard.models") : t("modelscard.models_and_groups")} confirm={t("modelscard.groups_and_idle_unload_times_are_written_to_the_config")}>
  {#if m.routingDraft}
    {#if m.routingDraft.use !== "capacity"}
      <SettingsGroups bind:draft={m.routingDraft} active={m.routingDraft.use === "group"} />
    {/if}
    <div class="min-w-0 space-y-2">
      <h5 class="font-medium">{t("modelscard.models")}</h5>
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="text-muted-foreground">
            <tr>
              <th class="py-1 font-normal">{t("modelscard.model")}</th>
              {#if m.routingDraft.use !== "capacity"}<th class="px-1 font-normal sm:px-2">{t("modelscard.group")}</th>{/if}
              <th class="px-1 font-normal sm:px-2" title={t("modelscard.seconds_without_requests_before_the_model_is_unloaded_0_never")}
                >{t("modelscard.idle_s")}</th
              >
            </tr>
          </thead>
          <tbody class="divide-y">
            {#each m.routingDraft.rows as row (row.id)}
              <tr>
                <td class="py-1 font-mono break-all">{row.id}</td>
                {#if m.routingDraft.use !== "capacity"}<td class="px-1 sm:px-2">
                  <select
                    class="h-7 max-w-28 rounded-md border border-input bg-background px-1.5 text-xs sm:max-w-none"
                    aria-label={t("modelscard.group_of", { model: row.id })}
                    bind:value={row.group}
                  >
                    <option value="">{t("modelscard.no_group")}</option>
                    {#each m.routingDraft.groups as g (g.name)}<option value={g.name}>{g.name}</option>{/each}
                  </select>
                </td>{/if}
                <td class="px-1 sm:px-2">
                  <Input
                    class="h-7 w-20 text-xs sm:w-32"
                    type="number"
                    min="0"
                    step="1"
                    placeholder={t("modelscard.global")}
                    aria-label={t("modelscard.idle_seconds_for", { model: row.id })}
                    value={row.ttl ?? ""}
                    oninput={(e) => {
                      const v = e.currentTarget.valueAsNumber;
                      row.ttl = Number.isNaN(v) ? null : v;
                    }}
                  />
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <p class="text-xs text-muted-foreground">
        {t("modelscard.empty_uses")} <code>globalTTL</code> ({globalText}{t("modelscard.label_0_keeps_the_model_loaded")}
      </p>
    </div>
  {/if}
</RoutingPartCard>
