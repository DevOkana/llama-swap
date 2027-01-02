<script lang="ts">
  import ListCard from "./ListCard.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import HelpTip from "./HelpTip.svelte";
  import { Input } from "$lib/components/ui/input";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import RoutingPartCard from "./RoutingPartCard.svelte";
  import SettingsGroups from "./SettingsGroups.svelte";
  import SettingsSearch from "./SettingsSearch.svelte";
  let query = $state("");
  let { m }: { m: SettingsStore } = $props();
  const filter = $derived((m.routingDraft?.rows.length ?? 0) > 8 ? query.trim().toLowerCase() : "");
  const rows = $derived(m.routingDraft?.rows.filter((row) => row.id.toLowerCase().includes(filter)) ?? []);
  const globalTTL = $derived(m.routing?.globalTTL ?? 0);
  const globalText = $derived(globalTTL > 0 ? `${globalTTL} s` : t("modelscard.never_unload"));
</script>

<RoutingPartCard {m} part="models" title={t("modelscard.models_and_groups")} confirm={t("modelscard.groups_and_idle_unload_times_are_written_to_the_config")}>
  {#if m.routingDraft}
    <SettingsGroups bind:name={m.newGroupName} bind:draft={m.routingDraft} active={m.routingDraft.use === "group"} />
    <ListCard label={t("modelscard.models")} count={rows.length} height="42dvh" fill rowsClass="scroll-pt-12">
      {#snippet controls()}
        <HelpTip text={t("modelscard.empty_uses") + " globalTTL (" + globalText + t("modelscard.label_0_keeps_the_model_loaded")} />
        {#if m.routingDraft && m.routingDraft.rows.length > 8}<SettingsSearch bind:query />{/if}
      {/snippet}
      <table class="w-full text-left text-xs">
        <thead class="sticky top-0 z-1 bg-background text-muted-foreground">
          <tr>
            <th class="py-1 font-normal">{t("modelscard.model")}</th>
            <th class="px-1 font-normal sm:px-2">{t("modelscard.group")}</th>
            <th class="px-1 font-normal sm:px-2" title={t("modelscard.seconds_without_requests_before_the_model_is_unloaded_0_never")}
              >{t("modelscard.idle_s")}</th
            >
          </tr>
        </thead>
        <tbody class="divide-y [&_td]:py-1">
          {#each rows as row (row.id)}
            <tr>
              <td class="py-1 font-mono break-all">{row.id}</td>
              <td class="px-1 sm:px-2">
                <select
                  class="h-7 max-w-28 rounded-md border border-input bg-background px-1.5 text-xs sm:max-w-52"
                  aria-label={t("modelscard.group_of", { model: row.id })}
                  bind:value={row.group}
                >
                  <option value="">{t("modelscard.no_group")}</option>
                  {#each m.routingDraft.groups as g (g.name)}<option value={g.name}>{g.name}</option>{/each}
                </select>
              </td>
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
          {:else}
            {#if filter}<tr><td colspan="3" class="text-muted-foreground">{t("settings.no_matches")}</td></tr>{/if}
          {/each}
        </tbody>
      </table>
    </ListCard>
  {/if}
</RoutingPartCard>
