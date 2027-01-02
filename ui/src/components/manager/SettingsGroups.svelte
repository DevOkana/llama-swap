<script lang="ts">
  import { tick } from "svelte";
  import ListCard from "./ListCard.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import HelpTip from "./HelpTip.svelte";
  import { Plus, Trash2 } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as Switch from "$lib/components/ui/switch";
  import { addGroup, groupMembers, removeGroup, setGroupFlag, toggleMember, type RoutingDraft } from "$lib/managerRouting";
  let { draft = $bindable(), active, name = $bindable() }: { draft: RoutingDraft; active: boolean; name: string } = $props();
  const members = $derived(groupMembers(draft.rows));
  let added = $state("");
  const flags = $derived([
    { key: "swap", label: t("settingsgroups.swap"), help: t("settingsgroups.members_load_one_at_a_time") },
    { key: "exclusive", label: t("settingsgroups.exclusive"), help: t("settingsgroups.loading_a_member_unloads_the_other_groups") },
    { key: "persistent", label: t("settingsgroups.persistent"), help: t("settingsgroups.other_groups_never_unload_this_one") },
  ] as const);
  let list: HTMLUListElement;
  async function add() {
    const n = name.trim();
    if (!n || draft.groups.some((g) => g.name === n)) return;
    addGroup(draft, n);
    added = n;
    name = "";
    await tick();
    list.lastElementChild?.scrollIntoView({ block: "nearest" });
  }
</script>

<div class="min-w-0 space-y-2">
  {#if !active}
    <p class="text-xs text-muted-foreground">{t("settingsgroups.the_capacity_router_ignores_groups_they_are_kept_for_switching_back")}</p>
  {/if}
  <ListCard label={t("settingsgroups.groups")} count={draft.groups.length} height="29dvh">
    {#snippet controls()}
      <div class="flex min-w-0 items-center gap-2">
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
    {/snippet}
    <ul bind:this={list} class="divide-y px-3 text-xs">
      {#each draft.groups as g (g.name)}
        <li class="space-y-1 py-1.5">
          <div class="flex items-center justify-between gap-2">
            <span class="font-mono font-medium break-all">{g.name}</span>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t("settingsgroups.remove_group", { group: g.name })}
              title={t("settingsgroups.remove_the_group_its_models_stay_without_a_group")}
              onclick={() => removeGroup(draft, g.name)}><Trash2 /></Button
            >
          </div>
          {#if active}
            <div class="flex flex-wrap gap-x-5 gap-y-2">
              {#each flags as f (f.key)}
                <label class="flex items-center gap-2" title={f.help}>
                  <Switch.Root size="sm" aria-label={t("settingsgroups.flag_for", { flag: f.label, group: g.name })} checked={g[f.key]} onCheckedChange={(on) => setGroupFlag(g, f.key, on)} />
                  {f.label}
                </label>
              {/each}
            </div>
          {/if}
          <div class="flex flex-wrap items-center gap-2">
            <Switch.Root size="sm" aria-label={t("settingsgroups.load_together_for", { group: g.name })} checked={g.loadTogether} onCheckedChange={(on) => setGroupFlag(g, "loadTogether", on)} />
            <span>{t("settingsgroups.load_together")}</span>
            <HelpTip text={t("settingsgroups.load_together_help") + (active ? " " + t("settingsgroups.load_together_turns_off_swap") : "")} />
          </div>
          <details open={g.name === added}>
            <summary class="cursor-pointer break-words">
              {t("settingsgroups.choose_models", { count: members.get(g.name)?.size ?? 0 })}
              <span class="font-mono text-muted-foreground wrap-anywhere">{[...(members.get(g.name) ?? [])].join(", ")}</span>
            </summary>
            <div class="mt-2 flex flex-wrap gap-1.5" role="group" aria-label={t("settingsgroups.models_of", { group: g.name })}>
              {#each draft.rows as row (row.id)}
                {@const other = row.group && row.group !== g.name ? row.group : ""}
                <Button
                  type="button"
                  size="sm"
                  class="h-auto min-h-7 max-w-full text-xs whitespace-normal wrap-anywhere"
                  variant={row.group === g.name ? "default" : "outline"}
                  aria-pressed={row.group === g.name}
                  title={other ? t("settingsgroups.in_group", { group: other }) : undefined}
                  onclick={() => toggleMember(row, g.name)}>{row.id}{other ? ` (${other})` : ""}</Button
                >
              {/each}
            </div>
          </details>
        </li>
      {:else}
        <li class="py-2 text-muted-foreground">{t("settingsgroups.no_groups")}</li>
      {/each}
    </ul>
  </ListCard>
</div>
