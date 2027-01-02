<script lang="ts">
  import ScrollRegion from "./ScrollRegion.svelte";
  import ListCard from "./ListCard.svelte";
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { onMount } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { bytes } from "$lib/manager";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  let { m }: { m: SettingsStore } = $props();
  let selected = $state<string[]>([]);
  let selectedBackups = $derived(m.backups.filter((backup) => selected.includes(backup.id) && !backup.latest));
  onMount(() => {
    void m.loadBackups();
    return () => { m.backupsConfirming = false; };
  });
  function toggle(id: string, checked: boolean) {
    selected = checked ? [...selected, id] : selected.filter((item) => item !== id);
  }
  async function remove() {
    if (await m.deleteBackups(selectedBackups.map((backup) => backup.id))) {
      selected = [];
      m.backupsConfirming = false;
    }
  }
</script>

<section class="min-w-0 space-y-3 text-sm" aria-label={t("backups.title")}>
  <p class="text-xs text-muted-foreground">{t("backups.description")}</p>
  {#if m.backupsError}<p role="alert" class="text-destructive">{m.backupsError}</p>{/if}
  <ListCard label={t("backups.files")} count={m.backups.length} fill>
    {#snippet controls()}
      <Button size="sm" variant="outline" disabled={!selectedBackups.length || m.backupsLoading} onclick={() => (m.backupsConfirming = true)}>{t("backups.delete")}</Button>
    {/snippet}
    {#if m.backupsLoaded && !m.backups.length}
      <p class="p-3 text-muted-foreground">{t("backups.empty")}</p>
    {:else}
      <ul class="divide-y px-3">
        {#each m.backups as backup (backup.id)}
          <li class="flex min-w-0 items-start gap-2 py-2">
            <input type="checkbox" class="mt-1 accent-primary" aria-label={t("backups.select", { name: backup.name })} disabled={backup.latest || m.backupsLoading} checked={selected.includes(backup.id)} onchange={(e) => toggle(backup.id, e.currentTarget.checked)} />
            <div class="min-w-0">
              <div class="font-mono text-xs wrap-anywhere">{backup.name}</div>
              <div class="text-xs text-muted-foreground">{new Date(backup.modifiedAt).toLocaleString(intlLocale())} · {bytes(backup.size)}{#if backup.latest} · {t("backups.latest")}{/if}</div>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </ListCard>
</section>

<Dialog.Root bind:open={m.backupsConfirming}>
  <Dialog.Content class="max-h-[90dvh] overflow-auto">
    <Dialog.Header>
      <Dialog.Title>{t("backups.confirm_title")}</Dialog.Title>
      <Dialog.Description>{t("backups.confirm_description")}</Dialog.Description>
    </Dialog.Header>
    <ScrollRegion label={t("backups.files")} height="32dvh">
      <ul class="text-sm">
        {#each selectedBackups as backup (backup.id)}<li class="font-mono text-xs wrap-anywhere">{backup.name}</li>{/each}
      </ul>
    </ScrollRegion>
    {#if m.backupsError}<p role="alert" class="text-destructive">{m.backupsError}</p>{/if}
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (m.backupsConfirming = false)}>{t("backups.cancel")}</Button>
      <Button disabled={!selectedBackups.length || m.backupsLoading} onclick={remove}>{t("backups.confirm")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
