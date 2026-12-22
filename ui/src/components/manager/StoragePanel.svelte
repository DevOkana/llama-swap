<script lang="ts">
  import { stateLabel } from "$lib/i18n/states.js";
  import { t } from "$lib/i18n/index.svelte.js";
  import { HardDrive, LoaderCircle, Search, Trash2 } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { bytes, type StorageItem } from "$lib/manager";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";

  let { m }: { m: SettingsStore } = $props();
  let selected = $state<string[]>([]);
  let confirmOpen = $state(false);

  type Row = { key: string; items: StorageItem[] };
  function rows(items: StorageItem[]): Row[] {
    const grouped = new Map<string, StorageItem[]>();
    for (const item of items) {
      const key = item.group || item.identity;
      grouped.set(key, [...(grouped.get(key) ?? []), item]);
    }
    return [...grouped].map(([key, files]) => ({ key, items: files.sort((a, b) => a.path.localeCompare(b.path)) }));
  }
  let leftoverRows = $derived(rows(m.storageItems.filter((item) => item.kind !== "unused_model")));
  let unusedRows = $derived(rows(m.storageItems.filter((item) => item.kind === "unused_model")));
  let leftoverKinds = $derived([...new Set(leftoverRows.map((row) => row.items[0].kind))].sort());
  let selectedItems = $derived(m.storageItems.filter((item) => selected.includes(item.identity)));
  let selectedBytes = $derived(selectedItems.reduce((sum, item) => sum + item.size, 0));
  let selectedRows = $derived([...leftoverRows, ...unusedRows].filter((row) => row.items.some((item) => selected.includes(item.identity))).length);
  let selectedUnusedRows = $derived(unusedRows.filter((row) => row.items.some((item) => selected.includes(item.identity))));

  const kindLabels: Record<string, string> = $derived({
    duplicate: t("storagepanel.duplicate_model_file"),
    partial_download: t("storagepanel.partial_download"),
    incomplete_model: t("storagepanel.incomplete_model"),
    config_backup: t("storagepanel.old_configuration_backup"),
    manager_temp: t("storagepanel.old_manager_temporary"),
    unused_model: t("storagepanel.unused_model_alt"),
  });
  const skipReasons: Record<string, string> = $derived({
    active_task: t("storagepanel.a_task_still_uses_this_file"),
    changed: t("storagepanel.the_file_changed_after_the_list_was_loaded"),
    file_open: t("storagepanel.a_process_still_has_this_file_open"),
    in_use: t("storagepanel.a_current_model_configuration_uses_this_file"),
    outside_storage_root: t("storagepanel.the_file_is_outside_an_allowed_storage_folder"),
    remove_failed: t("storagepanel.the_file_could_not_be_removed"),
    storage_root_changed: t("storagepanel.the_storage_folder_changed"),
    storage_root_unavailable: t("storagepanel.the_storage_folder_could_not_be_opened"),
    usage_unverified: t("storagepanel.model_usage_could_not_be_checked_safely"),
    duplicate_primary_preserved: t("storagepanel.kept_as_the_remaining_copy_of_a_selected_duplicate_pair"),
    cancelled: t("storagepanel.the_task_was_cancelled_before_this_file_was_removed"),
  });

  function rowName(row: Row) {
    if (row.items.length > 1 && row.items[0].group) {
      const path = row.items[0].path;
      return path.slice(path.lastIndexOf("/") + 1).replace(/-\d{5}-of-\d{5}(?=\.gguf$)/i, "");
    }
    return row.items[0]?.path.split(/[\\/]/).pop() ?? t("storagepanel.storage_item");
  }

  function rowChecked(row: Row) {
    return row.items.length > 0 && row.items.every((item) => selected.includes(item.identity));
  }

  function toggleRow(row: Row, checked: boolean) {
    const ids = new Set(selected);
    for (const item of row.items) checked ? ids.add(item.identity) : ids.delete(item.identity);
    selected = [...ids];
  }

  function selectAllLeftovers() {
    selected = [...new Set([...selected, ...leftoverRows.flatMap((row) => row.items.map((item) => item.identity))])];
  }

  async function removeSelected() {
    const identities = [...selected];
    if (await m.deleteStorage(identities)) {
      selected = [];
      confirmOpen = false;
    }
  }

  $effect(() => {
    if (m.response && !m.storageLoaded) void m.loadStorage();
  });
</script>

<section class="min-w-0 space-y-4 rounded-lg border p-4 text-sm" aria-labelledby="storage-title">
  <header class="flex flex-wrap items-center justify-between gap-3">
    <div>
      <h4 id="storage-title" class="font-semibold">{t("storagepanel.storage")}</h4>
      <p class="text-xs text-muted-foreground">{t("storagepanel.disk_usage_and_files_that_may_be_safe_to_remove")}</p>
    </div>
    {#if m.response}
      <div class="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" disabled={m.storageLoading} onclick={() => m.loadStorage()}>
          {#if m.storageLoading}<LoaderCircle class="size-4 animate-spin" />{:else}<Search class="size-4" />{/if}
          {t("storagepanel.find_leftovers")}
        </Button>
        <Button size="sm" variant="outline" disabled={m.storageLoading} onclick={() => m.findStorageDuplicates()}>
          {t("storagepanel.find_duplicates")}
        </Button>
      </div>
    {/if}
  </header>

  {#if !m.response}
    <p class="text-muted-foreground">{t("storagepanel.sign_in_to_model_manager_to_inspect_storage")}</p>
  {:else}
    <p class="text-xs text-muted-foreground">{t("storagepanel.find_duplicates_reads_model_files_to_compare_their_contents")}</p>
    {#if m.storageError}<p role="alert" class="text-destructive">{m.storageError}</p>{/if}

    <div class="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,18rem),1fr))]">
      {#each m.storageDevices as device (device.identity)}
        {@const total = Math.max(1, device.totalBytes)}
        {@const segments = [
          { label: t("storagepanel.in_use"), bytes: device.inUseBytes, color: "bg-primary" },
          { label: t("storagepanel.unused_models"), bytes: device.unconfiguredBytes, color: "bg-sky-500" },
          { label: t("storagepanel.leftovers"), bytes: device.leftoverBytes, color: "bg-amber-500" },
          { label: t("storagepanel.other"), bytes: device.otherBytes, color: "bg-slate-400" },
          { label: t("storagepanel.free"), bytes: device.freeBytes, color: "bg-emerald-500" },
        ]}
        <article class="min-w-0 space-y-2 rounded-md border p-3">
          <div class="flex items-center gap-2 font-medium" title={device.identity}><HardDrive class="size-4 shrink-0" />{device.paths[0] ?? t("storagepanel.local_storage")}</div>
          {#if device.error}
            <p class="text-destructive">{device.error}</p>
          {:else}
            <div class="flex h-3 overflow-hidden rounded-full bg-muted" role="img" aria-label={t("storagepanel.disk_usage_for", { disk: device.paths[0] ?? device.identity })}>
              {#each segments as segment (segment.color)}
                <span class={segment.color} style={`width:${segment.bytes / total * 100}%`}></span>
              {/each}
            </div>
            <div class="grid grid-cols-2 gap-x-3 gap-y-1 text-xs">
              {#each segments as segment (segment.color)}
                <span class="flex items-baseline gap-1.5"><span class={`size-2 shrink-0 rounded-full ${segment.color}`} aria-hidden="true"></span><span class="tabular-nums">{segment.label} {bytes(segment.bytes)}</span></span>
              {/each}
              <span class="pl-3.5 tabular-nums">{t("storagepanel.total")} {bytes(device.totalBytes)}</span>
            </div>
            {#each device.paths.slice(1) as path}<p class="break-all text-xs text-muted-foreground">{path}</p>{/each}
          {/if}
        </article>
      {:else}
        <p class="text-muted-foreground">{t("storagepanel.no_local_storage_disks_were_detected")}</p>
      {/each}
    </div>

    {#if m.storageTask}
      <div class="space-y-2 rounded-md border p-3" aria-live="polite">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <strong>{m.storageTaskAction === "scan" ? t("storagepanel.duplicate_scan") : t("storagepanel.storage_deletion")}: {stateLabel(m.storageTask.state)}</strong>
          {#if m.storageTask.state === "queued" || m.storageTask.state === "running"}
            <Button size="sm" variant="outline" disabled={m.storageLoading} onclick={() => m.cancelStorageTask()}>{t("storagepanel.cancel_task")}</Button>
          {/if}
        </div>
        {#if m.storageTask.bytesTotal > 0}
          <progress class="w-full accent-primary" aria-label={t("storagepanel.storage_task_progress")} value={m.storageTask.bytesDone} max={m.storageTask.bytesTotal}></progress>
        {/if}
        {#if m.storageTask.error}<p role="alert" class="text-destructive">{m.storageTask.error}</p>{/if}
        {#if m.storageTaskAction === "scan" && m.storageTask.state === "done" && m.storageTask.result?.duplicates?.length === 0}
          <p>{t("storagepanel.no_exact_duplicates_found")}</p>
        {/if}
        {#if m.storageTaskAction === "delete" && m.storageTask.result?.entries}
          {@const removed = m.storageTask.result.entries.filter((entry) => entry.status === "deleted").length}
          <p>{t(removed === 1 ? "storagepanel.file_removed" : "storagepanel.files_removed", { count: removed })}</p>
          {#each m.storageTask.result.entries.filter((entry) => entry.status === "skipped") as entry (entry.identity)}
            <p class="break-all text-amber-700 dark:text-amber-400"><code>{entry.path}</code> — {skipReasons[entry.code ?? ""] ?? t("storagepanel.the_file_was_kept_because_it_could_not_be_verified")}</p>
          {/each}
        {/if}
      </div>
    {/if}

    {#if m.storageItems.length}
      <div class="flex flex-wrap items-center gap-2 border-b pb-3">
        <Button size="sm" variant="outline" disabled={!leftoverRows.length || m.storageLoading} onclick={selectAllLeftovers}>{t("storagepanel.select_all_leftovers")}</Button>
        <Button size="sm" variant="ghost" disabled={!selected.length || m.storageLoading} onclick={() => (selected = [])}>{t("storagepanel.clear_selection")}</Button>
        <span class="ml-auto text-xs text-muted-foreground">{t("storagepanel.selection_count", { rows: selectedRows, files: selectedItems.length, size: bytes(selectedBytes) })}</span>
        <Button size="sm" variant="destructive" disabled={!selected.length || m.storageLoading} onclick={() => (confirmOpen = true)}><Trash2 class="size-4" />{t("storagepanel.delete_selected")}</Button>
      </div>

      {#if leftoverRows.length}
        <section class="space-y-2" aria-labelledby="leftovers-heading">
          <h5 id="leftovers-heading" class="font-medium">{t("storagepanel.leftovers_2")}</h5>
          {#each leftoverKinds as kind (kind)}
            <section class="space-y-2" aria-label={kindLabels[kind] ?? kind}>
              <h6 class="pt-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{kindLabels[kind] ?? kind}</h6>
              {#each leftoverRows.filter((row) => row.items[0].kind === kind) as row (row.key)}
                <article class="min-w-0 space-y-2 rounded-md border p-3">
                  <div class="flex min-w-0 items-start gap-3">
                    <input type="checkbox" aria-label={t("storagepanel.select_row", { name: rowName(row) })} checked={rowChecked(row)} onchange={(event) => toggleRow(row, event.currentTarget.checked)} />
                    <div class="min-w-0 flex-1">
                      <p class="font-medium">{rowName(row)}</p>
                      {#if row.items.length > 1}<p class="text-xs text-muted-foreground">{t("storagepanel.row_files", { count: row.items.length, size: bytes(row.items.reduce((sum, item) => sum + item.size, 0)) })}</p>{/if}
                      {#each row.items as item (item.identity)}
                        <p class="mt-1 break-all text-xs"><code>{item.path}</code><span class="ml-2 text-muted-foreground">{bytes(item.size)}</span></p>
                        {#if item.duplicateOf}<p class="break-all text-xs text-muted-foreground">{t("storagepanel.duplicate_of")} <code>{item.duplicateOf}</code></p>{/if}
                        {#if item.role === "vision_file"}<p class="text-xs text-muted-foreground">{t("storagepanel.vision_file")}</p>{/if}
                        {#if item.role === "draft_model"}<p class="text-xs text-muted-foreground">{t("storagepanel.draft_model")}</p>{/if}
                        {#if item.folderModelInUse}<p class="text-xs text-muted-foreground">{t("storagepanel.another_model_in_this_folder_is_in_use")}</p>{/if}
                      {/each}
                    </div>
                  </div>
                </article>
              {/each}
            </section>
          {/each}
        </section>
      {/if}

      <section class="space-y-2" aria-labelledby="unused-heading">
        <h5 id="unused-heading" class="font-medium">{t("storagepanel.unused_models_2")}</h5>
        {#if unusedRows.length}
          <p class="text-xs text-muted-foreground">{t("storagepanel.these_models_are_not_selected_by_default_select_them_individually_or_b")}</p>
          {#each unusedRows as row (row.key)}
            {@const first = row.items[0]}
            <article class="min-w-0 rounded-md border p-3">
              <div class="flex min-w-0 items-start gap-3">
                <input type="checkbox" aria-label={t("storagepanel.select_unused_model", { name: rowName(row) })} checked={rowChecked(row)} onchange={(event) => toggleRow(row, event.currentTarget.checked)} />
                <div class="min-w-0 flex-1">
                  <p class="font-medium">{first.role === "vision_file" ? t("storagepanel.vision_file") : first.role === "draft_model" ? t("storagepanel.draft_model") : t("storagepanel.unused_model_alt")} · {rowName(row)}</p>
                  {#each row.items as item (item.identity)}
                    <p class="mt-1 break-all text-xs"><code>{item.path}</code><span class="ml-2 text-muted-foreground">{bytes(item.size)}</span></p>
                    {#if item.folderModelInUse}<p class="text-xs text-muted-foreground">{t("storagepanel.another_model_in_this_folder_is_in_use")}</p>{/if}
                    {#if item.duplicateOf}<p class="break-all text-xs text-muted-foreground">{t("storagepanel.duplicate_of")} <code>{item.duplicateOf}</code></p>{/if}
                  {/each}
                </div>
              </div>
            </article>
          {/each}
        {:else}<p class="text-muted-foreground">{t("storagepanel.no_unused_models_found")}</p>{/if}
      </section>
    {:else if m.storageLoaded}
      <p class="text-muted-foreground">{t("storagepanel.no_storage_leftovers_found")}</p>
    {/if}
  {/if}
</section>

<Dialog.Root bind:open={confirmOpen}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("storagepanel.delete_selected_files")}</Dialog.Title>
      <Dialog.Description>
        {t("storagepanel.selection_warning", { items: t(selectedRows === 1 ? "storagepanel.item_count" : "storagepanel.items_count", { count: selectedRows }), files: t(selectedItems.length === 1 ? "storagepanel.file_count" : "storagepanel.files_count", { count: selectedItems.length }), size: bytes(selectedBytes) })}
        {#if selectedUnusedRows.length}
          {t(selectedUnusedRows.length === 1 ? "storagepanel.includes_one_model" : "storagepanel.includes_models", { count: selectedUnusedRows.length, names: selectedUnusedRows.map(rowName).join(", ") })}
        {:else}{t("storagepanel.it_includes_no_unused_models")}{/if}
      </Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" disabled={m.storageLoading} onclick={() => (confirmOpen = false)}>{t("storagepanel.cancel")}</Button>
      <Button variant="destructive" disabled={m.storageLoading || !selected.length} onclick={removeSelected}>{t("storagepanel.delete_files")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
