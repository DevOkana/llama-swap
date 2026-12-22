<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Button } from "$lib/components/ui/button";
  import { localSize, type Local } from "$lib/manager";
  import { useManager } from "$lib/managerStore.svelte";
  const m = useManager();
  let { file }: { file: Local } = $props();
  const selectorSets = $derived(m.status?.selectors?.filter((set) => set.targets.some((id) => file.registered?.includes(id))) ?? []);
</script>

<Dialog.Header>
  <Dialog.Title>{file.paths && file.paths.length > 1 ? t("deletedialog.delete_this_asset_set") : t("deletedialog.delete_this_model_file")}</Dialog.Title>
  <Dialog.Description class="wrap-anywhere">{file.path}</Dialog.Description>
</Dialog.Header>
<p>{localSize(file)} · {file.paths && file.paths.length > 1 ? t("deletedialog.all_listed_files") : t("deletedialog.the_file_and_all_parts")} {t("deletedialog.will_be_deleted_from_disk")}</p>
{#if file.registered?.length}
  <p>
    {t("deletedialog.also_removes")} <strong>{file.registered.join(", ")}</strong> {t("deletedialog.from_the_config_backup_kept_this_runs_as_a_task_once_no_model_is_loade")}
  </p>
  {#each selectorSets as set (set.id)}<p>{t("deletedialog.only_registrations_that_use_this_file_are_removed_selector")} <strong>{set.id}</strong> {t("deletedialog.keeps_its_other_targets")}</p>{/each}
{/if}
<strong class="text-destructive">{t("deletedialog.this_cannot_be_undone")}</strong>
<Dialog.Footer>
  <Button variant="outline" disabled={m.loading} onclick={() => m.close()}>{t("deletedialog.cancel")}</Button>
  <Button
    variant="destructive"
    disabled={m.loading || (!file.registered?.length && !!m.running.length)}
    onclick={() => m.remove()}
  >
    {t("deletedialog.delete_permanently")}
  </Button>
</Dialog.Footer>
