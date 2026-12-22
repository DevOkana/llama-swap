<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Plus, Trash2 } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as Switch from "$lib/components/ui/switch";
  import { addGroup, groupMembers, removeGroup, type RoutingDraft } from "$lib/managerRouting";
  let { draft = $bindable(), active }: { draft: RoutingDraft; active: boolean } = $props();
  const members = $derived(groupMembers(draft.rows));
  let name = $state("");
  const flags = $derived([
    { key: "swap", label: t("settingsgroups.swap"), help: t("settingsgroups.members_load_one_at_a_time") },
    { key: "exclusive", label: t("settingsgroups.exclusive"), help: t("settingsgroups.loading_a_member_unloads_the_other_groups") },
    { key: "persistent", label: t("settingsgroups.persistent"), help: t("settingsgroups.other_groups_never_unload_this_one") },
  ] as const);
  function add() {
    const n = name.trim();
    if (!n || draft.groups.some((g) => g.name === n)) return;
    addGroup(draft, n);
    name = "";
  }
</script>

<div class="min-w-0 space-y-2">
  <h5 class="font-medium">{t("settingsgroups.groups")}</h5>
  {#if !active}
    <p class="text-xs text-muted-foreground">{t("settingsgroups.the_capacity_router_ignores_groups_they_are_kept_for_switching_back")}</p>
  {/if}
  <table class="w-full table-fixed text-left text-xs">
    <thead class="text-muted-foreground">
      <tr>
        <th class="py-1 font-normal">{t("settingsgroups.name")}</th>
        {#each flags as f (f.key)}<th class="w-14 px-1 font-normal sm:w-20" title={f.help}
            ><span class="sm:hidden">{f.label.slice(0, 4)}.</span><span class="hidden sm:inline">{f.label}</span></th
          >{/each}
        <th class="hidden w-16 px-1 font-normal sm:table-cell">{t("settingsgroups.models")}</th>
        <th class="w-9"><span class="sr-only">{t("settingsgroups.remove")}</span></th>
      </tr>
    </thead>
    <tbody class="divide-y">
      {#each draft.groups as g (g.name)}
        <tr>
          <td class="py-1 font-mono break-all">{g.name}</td>
          {#each flags as f (f.key)}
            <td class="px-1"><Switch.Root size="sm" aria-label={f.label + " for " + g.name} bind:checked={g[f.key]} /></td>
          {/each}
          <td class="hidden px-1 tabular-nums sm:table-cell">{members.get(g.name)?.size ?? 0}</td>
          <td class="text-right">
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t("settingsgroups.remove_group", { group: g.name })}
              title={t("settingsgroups.remove_the_group_its_models_stay_without_a_group")}
              onclick={() => removeGroup(draft, g.name)}><Trash2 /></Button
            >
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
  <div class="flex gap-2">
    <Input
      class="h-8 max-w-48"
      placeholder={t("settingsgroups.new_group")}
      aria-label={t("settingsgroups.new_group_name")}
      bind:value={name}
      onkeydown={(e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          add();
        }
      }}
    />
    <Button size="sm" variant="outline" disabled={!name.trim()} onclick={add}><Plus />{t("settingsgroups.add")}</Button>
  </div>
</div>
