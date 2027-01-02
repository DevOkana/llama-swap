<script lang="ts">
  import ScrollRegion from "./ScrollRegion.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import { Button } from "$lib/components/ui/button";
  import { ArrowRightLeft, Ellipsis, Pencil, Trash2 } from "@lucide/svelte";
  import { localName, localSize, diskName, localBlocks, type Local } from "$lib/manager";
  import { useManager } from "$lib/managerStore.svelte";
  import DiskUsage from "./DiskUsage.svelte";
  import MoveDialog from "./MoveDialog.svelte";
  import RegisterDialog from "./RegisterDialog.svelte";
  import DeleteDialog from "./DeleteDialog.svelte";
  import Message from "./Message.svelte";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import * as Dialog from "$lib/components/ui/dialog";
  import SettingsSearch from "./SettingsSearch.svelte";
  const m = useManager();
  let query = $state("");
  let registered = $state(false);
  const filter = $derived(query.trim().toLowerCase());
  const matches = $derived(m.models.filter((file) => !filter || [file.path, file.dir, ...(file.registered ?? [])]
    .some((value) => value.toLowerCase().includes(filter))));
  const pending = $derived(matches.filter((f) => !f.mmproj && !f.registered?.length));
  const linked = $derived(matches.filter((f) => !f.mmproj && f.registered?.length));
  const projectors = $derived(matches.filter((f) => f.mmproj));
</script>

<div class="min-w-0 space-y-3">
  <DiskUsage />
  <div class="rounded-lg border">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b p-2">
      <div class="flex flex-wrap gap-1">
        {#each [false, true] as linkedOnly}
          <Button size="sm" variant={registered === linkedOnly ? "secondary" : "ghost"}
            aria-pressed={registered === linkedOnly} onclick={() => registered = linkedOnly}>
            {linkedOnly ? t("localpanel.registered") : t("localpanel.not_registered")} ({linkedOnly ? linked.length : pending.length})
          </Button>
        {/each}
      </div>
      <SettingsSearch bind:query files />
    </div>
    {#key registered}
      <ScrollRegion label={registered ? t("localpanel.registered") : t("localpanel.not_registered")} height="46dvh">
        {@render files(registered ? linked : pending)}
      </ScrollRegion>
    {/key}
  </div>
  {#if projectors.length}
    <details class="rounded-lg border open:mb-20">
      <summary class="cursor-pointer px-3 py-2 font-medium">{t("localpanel.projectors")} ({projectors.length})</summary>
      <p class="px-3 pb-2 text-xs text-muted-foreground">{t("manager.vision_projectors_are_chosen_when_registering_a_model")}</p>
      <ScrollRegion label={t("localpanel.projectors")} height="28dvh" rowsClass="divide-y border-t">
        {@render files(projectors)}
      </ScrollRegion>
    </details>
  {/if}
</div>

{#snippet files(rows: Local[])}
  {#each rows as f (f.dir + ":" + f.path)}
    {const targets = $derived(m.disks.filter((d) => d.id !== f.dir))}
    {const why = $derived(localBlocks(f, m.disks, m.templates.length, m.running))}
    {const sourceDisk = $derived(m.disks.find((d) => d.id === f.dir))}
    {const fastDisk = $derived(m.disks.find((d) => d.id !== f.dir && /nvme|ssd/i.test(d.label + " " + d.id)))}
    {const activeReservation = $derived(fastDisk ? m.tasks.filter((t) => (t.resume?.dir === fastDisk.id || t.moveTargetDir === fastDisk.id) && ["queued", "running", "paused", "interrupted"].includes(t.state)).reduce((sum, t) => sum + (t.reservedBytes ?? 0), 0) : 0)}
    {const shortBytes = $derived(fastDisk ? Math.max(0, f.size + fastDisk.totalBytes * m.margin / 100 + activeReservation - fastDisk.freeBytes) : 0)}
    {const slow = $derived(!!f.registered?.length && !!sourceDisk && /hdd/i.test(sourceDisk.label) && !!fastDisk)}
    {const selectorSets = $derived(m.status?.selectors?.filter((set) => set.targets.some((id) => f.registered?.includes(id))) ?? [])}
    <div class="space-y-1 px-3 py-1.5">
      <div class="flex flex-wrap items-center gap-2">
        <div class="min-w-0 flex-1 wrap-anywhere">
          <p class="font-medium" title={f.path}>{localName(f)}</p>
          <div class="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
            <span>{f.dir} · {localSize(f)}{f.mmproj ? " · " + f.path.split("/").slice(-2, -1).join("") : ""}</span>
            {#each f.registered ?? [] as id (id)}
              <span class="flex items-center gap-1">
                <a class="text-foreground underline-offset-4 hover:underline" href={"#/models/" + encodeURIComponent(id)}>{id}</a>
                <Button variant="ghost" size="icon-sm" class="size-6" aria-label={t("localpanel.edit") + " " + id} title={t("localpanel.edit")}
                  disabled={m.loading} onclick={() => m.edit(id)}><Pencil class="size-3.5" /></Button>
              </span>
            {/each}
          </div>
          {#if slow && shortBytes > 0}
            <p class="text-xs text-amber-700 dark:text-amber-400">{t("localpanel.nvme_needs")} {localSize({ ...f, size: shortBytes })} {t("localpanel.more_free_for_this_move")}</p>
          {/if}
          {#each selectorSets as set (set.id)}<p class="text-xs text-muted-foreground">{t("localpanel.target_of_selector")} {set.id}{t("localpanel.moving_or_deleting_this_file_updates_only_registrations_that_reference")}</p>{/each}
        </div>
        <div class="flex flex-wrap items-center gap-2">
          {#if slow && fastDisk && shortBytes === 0}
            <Button size="sm" variant="outline" title={t("localpanel.stored_on_hdd")} disabled={m.loading || !!why.move || !!fastDisk.error} onclick={() => m.open("move", f, fastDisk.id)}>{t("localpanel.move_to_nvme")}</Button>
          {/if}
          {#if !f.mmproj && !f.registered?.length}
            <Button size="sm" disabled={m.loading || !!why.register} onclick={() => m.open("register", f)}>
              {t("localpanel.register")}
            </Button>
          {/if}
          <DropdownMenu.Root>
            <DropdownMenu.Trigger aria-label={t("localpanel.actions", { file: localName(f) })} disabled={m.loading}
              class="inline-flex size-8 items-center justify-center rounded-md border hover:bg-muted">
              <Ellipsis class="size-4" />
            </DropdownMenu.Trigger>
            <DropdownMenu.Content align="end">
              {#each targets as d (d.id)}
                <DropdownMenu.Item disabled={!!why.move || !!d.error} onSelect={() => m.open("move", f, d.id)}>
                  <ArrowRightLeft />{t("localpanel.move_to_2")} {diskName(d)}
                </DropdownMenu.Item>
              {/each}
              <DropdownMenu.Item variant="destructive" disabled={!!why.delete} onSelect={() => m.open("delete", f)}>
                <Trash2 />{t("localpanel.delete")}
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Root>
        </div>
      </div>
      {#if !f.mmproj && !f.registered?.length && why.register}<p class="text-xs text-muted-foreground">{why.register}</p>{/if}
      {#if why.delete && (f.mmproj || f.registered?.length || why.delete !== why.register)}
        <p class="text-xs text-muted-foreground">{why.delete}</p>
      {/if}
    </div>
  {:else}<p class="p-3 text-muted-foreground">{filter ? t("settings.no_matches") : t("localpanel.no_files_in_this_section")}</p>{/each}
{/snippet}
{#if m.selected && m.action}
  <Dialog.Root
    open={true}
    onOpenChange={(open) => {
      if (!open && !m.loading) m.close();
    }}
  >
    <Dialog.Content class="max-h-[90dvh] overflow-auto sm:max-w-2xl" showCloseButton={!m.loading}>
      {#if m.action === "register"}<RegisterDialog />
      {:else if m.action === "move"}<MoveDialog file={m.selected} />
      {:else}<DeleteDialog file={m.selected} />{/if}
      <Message />
    </Dialog.Content>
  </Dialog.Root>
{/if}
