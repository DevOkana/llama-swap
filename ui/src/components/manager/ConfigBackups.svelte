<script lang="ts">
  import { t, intlLocale } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { bytes } from "$lib/manager";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  let { m }: { m: SettingsStore } = $props();
  let selected = $state<string[]>([]);
  let confirmOpen = $state(false);
  let selectedBackups = $derived(m.backups.filter((backup) => selected.includes(backup.id) && !backup.latest));
  $effect(() => {
    if (!m.backupsLoaded && !m.backupsLoading && !m.backupsError) void m.loadBackups();
  });
  function toggle(id: string, checked: boolean) {
    selected = checked ? [...selected, id] : selected.filter((item) => item !== id);
  }
  async function remove() {
    if (await m.deleteBackups(selectedBackups.map((backup) => backup.id))) {
      selected = [];
      confirmOpen = false;
    }
  }
</script>

<section class="min-w-0 space-y-3 rounded-lg border p-4 text-sm" aria-labelledby="backups-title">
  <header class="flex flex-wrap items-start justify-between gap-3">
    <div class="min-w-0">
      <h4 id="backups-title" class="font-semibold">{t("backups.title")}</h4>
      <p class="text-xs text-muted-foreground">{t("backups.description")}</p>
    </div>
    <Button size="sm" variant="outline" disabled={m.backupsLoading} onclick={() => m.loadBackups()}>{t("backups.refresh")}</Button>
  </header>
  {#if m.backupsError}<p role="alert" class="text-destructive">{m.backupsError}</p>{/if}
  {#if m.backupsLoaded && !m.backups.length}
    <p class="text-muted-foreground">{t("backups.empty")}</p>
  {:else}
    <ul class="divide-y">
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
  <Button size="sm" variant="outline" disabled={!selectedBackups.length || m.backupsLoading} onclick={() => (confirmOpen = true)}>{t("backups.delete")}</Button>
</section>

<Dialog.Root bind:open={confirmOpen}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("backups.confirm_title")}</Dialog.Title>
      <Dialog.Description>{t("backups.confirm_description")}</Dialog.Description>
    </Dialog.Header>
    <ul class="max-h-48 overflow-auto text-sm">
      {#each selectedBackups as backup (backup.id)}<li class="font-mono text-xs wrap-anywhere">{backup.name}</li>{/each}
    </ul>
    {#if m.backupsError}<p role="alert" class="text-destructive">{m.backupsError}</p>{/if}
    <Dialog.Footer>
      <Button variant="outline" onclick={() => (confirmOpen = false)}>{t("backups.cancel")}</Button>
      <Button disabled={!selectedBackups.length || m.backupsLoading} onclick={remove}>{t("backups.confirm")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
