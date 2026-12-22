<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Button } from "$lib/components/ui/button";
  import { bytes, hasRoom, diskName, localSize, type Local } from "$lib/manager";
  import { useManager } from "$lib/managerStore.svelte";
  const m = useManager();
  let { file }: { file: Local } = $props();
  const selectorSets = $derived(m.status?.selectors?.filter((set) => set.targets.some((id) => file.registered?.includes(id))) ?? []);
  let target = $derived(m.disks.find((d) => d.id === m.target && d.id !== file.dir));
  let fits = $derived(hasRoom(target, file.size, m.margin));
</script>

<Dialog.Header>
  <Dialog.Title>{t("movedialog.move_to")} {target ? diskName(target) : t("movedialog.another_disk")}?</Dialog.Title>
  <Dialog.Description class="wrap-anywhere">{file.path}</Dialog.Description>
</Dialog.Header>
{#if target}
  <dl class="grid min-w-0 grid-cols-[auto_1fr] gap-x-4 gap-y-2 tabular-nums">
    <dt>{t("movedialog.destination")}</dt>
    <dd class="wrap-anywhere">{target.path}</dd>
    <dt>{t("movedialog.size")}</dt>
    <dd>{localSize(file)}</dd>
    <dt>{t("movedialog.free_after_move")}</dt>
    <dd>
      {bytes(Math.max(0, target.freeBytes - file.size))} · {m.margin}{t("movedialog.reserved")}
    </dd>
  </dl>
  {#if file.parts > 1}<p>{file.paths && file.paths.length > 1 ? t("movedialog.all_listed_assets") : t("movedialog.all_parts")} {t("movedialog.will_move_the_server_checks_their_combined_size_before_queuing_the_mov")}</p>{/if}
{/if}
{#if !fits}<p role="alert" class="text-destructive">
    {t("movedialog.the_destination_is_unavailable_or_has_insufficient_space_after_the_req")}
  </p>{/if}
{#if file.registered?.length}
  <p class="wrap-anywhere">
    {file.registered.join(", ")} {t("movedialog.will_point_to_the_new_path_the_config_is_updated_when_the_server_is_id")}
  </p>
  {#each selectorSets as set (set.id)}<p>{t("movedialog.registrations_that_use_this_file_will_point_to_the_moved_gguf_other_re")}</p>{/each}
{/if}
<Dialog.Footer>
  <Button variant="outline" disabled={m.loading} onclick={() => m.close()}>{t("movedialog.cancel")}</Button>
  <Button disabled={!fits || m.loading} onclick={() => m.move()}>{t("movedialog.move")}</Button>
</Dialog.Footer>
