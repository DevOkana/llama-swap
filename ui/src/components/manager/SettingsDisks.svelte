<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Plus, HardDrive, Trash2 } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { dirFromMount, type Directory, type Mount } from "$lib/managerSettings";
  import StorageMeter from "../StorageMeter.svelte";
  let { dirs = $bindable(), mounts }: { dirs: Directory[]; mounts: Mount[] } = $props();
  let picking = $state(false);
  // The mount holding a directory: the longest mount path that prefixes it.
  function mountOf(path: string) {
    return mounts
      .filter((m) => path === m.path || path.startsWith(m.path.replace(/\/$/, "") + "/"))
      .sort((a, b) => b.path.length - a.path.length)[0];
  }
  function add(dir: Directory) {
    dirs = [...dirs, dir];
    picking = false;
  }
</script>

<section class="space-y-3">
  <div class="flex items-center justify-between gap-2">
    <h5 class="font-medium">{t("settingsdisks.disks")}</h5>
    <Button size="sm" variant="outline" aria-expanded={picking} onclick={() => (picking = !picking)}>
      {#if picking}{t("settingsdisks.cancel")}{:else}<Plus />{t("settingsdisks.add_disk")}{/if}
    </Button>
  </div>
  {#if picking}
    <div class="space-y-2 rounded-lg border p-3">
      <p class="text-xs text-muted-foreground">
        {t("settingsdisks.pick_a_disk_of_this_machine_id_label_and_directory_are_filled_in_and_c")}
      </p>
      <div class="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,13rem),1fr))]">
        {#each mounts as mount}
          <button
            type="button"
            class="rounded-md border p-2.5 text-left hover:bg-muted/40 disabled:opacity-50"
            disabled={mount.readOnly}
            onclick={() => add(dirFromMount(mount, dirs))}
          >
            <span class="flex items-center gap-2 font-medium wrap-anywhere">
              <HardDrive class="size-4 shrink-0" />{mount.path}{mount.kind ? " · " + mount.kind.toUpperCase() : ""}{mount.readOnly
                ? t("settingsdisks.read_only")
                : ""}
            </span>
            <span class="block text-xs text-muted-foreground wrap-anywhere">{mount.device} · {mount.fstype}</span>
            <StorageMeter freeBytes={mount.freeBytes} totalBytes={mount.totalBytes} />
          </button>
        {:else}<p class="text-xs">{t("settingsdisks.no_local_mounts_reported")}</p>{/each}
      </div>
      <Button variant="ghost" size="sm" onclick={() => add({ id: "", label: "", path: "", kind: "gguf" })}>{t("settingsdisks.enter_path_manually")}</Button>
    </div>
  {/if}
  {#if dirs.length}
    <div class="@container overflow-x-auto">
      <table class="w-full text-left text-xs">
        <thead class="text-muted-foreground">
          <tr>
            <th class="py-1 font-normal">ID</th>
            <th class="hidden px-2 font-normal @2xl:table-cell">{t("settingsdisks.label")}</th>
            <th class="px-2 font-normal">{t("settingsdisks.directory")}</th>
            <th class="hidden px-2 font-normal @2xl:table-cell">{t("settingsdisks.free")}</th>
            <th class="px-2 font-normal">{t("settingsdisks.type")}</th>
            <th><span class="sr-only">{t("settingsdisks.remove")}</span></th>
          </tr>
        </thead>
        <tbody class="divide-y">
          {#each dirs as dir, i (dir)}
            {@const mount = mountOf(dir.path)}
            <tr>
              <td class="w-20 py-1 align-top @2xl:w-24 @2xl:align-middle"
                ><Input class="h-7 text-xs" required maxlength={32} placeholder={t("settingsdisks.hdd")} aria-label={t("settingsdisks.disk_id")} bind:value={dir.id} />
                <Input class="mt-1 h-7 text-xs @2xl:hidden" placeholder={t("settingsdisks.hdd_2")} aria-label={t("settingsdisks.disk_label")} bind:value={dir.label} /></td
              >
              <td class="hidden w-28 px-2 @2xl:table-cell"
                ><Input class="h-7 text-xs" placeholder={t("settingsdisks.hdd_2")} aria-label={t("settingsdisks.disk_label")} bind:value={dir.label} /></td
              >
              <td class="px-2"
                ><Input
                  class="h-7 font-mono text-xs"
                  required
                  placeholder={t("settingsdisks.models_gguf")}
                  aria-label={t("settingsdisks.directory_path")}
                  bind:value={dir.path}
                />
                <span class="mt-1 block @2xl:hidden">
                  {#if mount}<StorageMeter freeBytes={mount.freeBytes} totalBytes={mount.totalBytes} />{/if}
                </span></td
              >
              <td class="hidden w-32 px-2 @2xl:table-cell">
                {#if mount}<StorageMeter freeBytes={mount.freeBytes} totalBytes={mount.totalBytes} />{:else}<span
                    class="text-muted-foreground">—</span
                  >{/if}
              </td>
              <td class="px-2"><select aria-label={t("settingsdisks.directory_type_of", { id: dir.id || i + 1 })} class="h-7 rounded border bg-background px-1 text-xs" bind:value={dir.kind}><option value="gguf">{t("settingsdisks.gguf_downloads")}</option><option value="assets">{t("settingsdisks.model_assets")}</option></select></td>
              <td class="w-8 text-right">
                <Button
                  size="icon-sm"
                  variant="ghost"
                  class="text-destructive"
                  aria-label={t("settingsdisks.remove_disk", { disk: dir.id || i + 1 })}
                  title={t("settingsdisks.remove")}
                  onclick={() => dirs.splice(i, 1)}><Trash2 /></Button
                >
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else}<p class="text-xs text-muted-foreground">{t("settingsdisks.add_a_directory_to_enable_downloads")}</p>{/if}
</section>
