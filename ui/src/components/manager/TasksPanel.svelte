<script lang="ts">
  import ListCard from "./ListCard.svelte";
  import { t } from "$lib/i18n/index.svelte.js";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Button } from "$lib/components/ui/button";
  import { taskMessage, taskTitle } from "$lib/taskText";
  import { active, bytes, progressLabel, taskStates } from "$lib/manager";
  import { useManager } from "$lib/managerStore.svelte";
  const m = useManager();
  const kinds = $derived({ edit: t("taskspanel.edit"), move: t("taskspanel.move"), download: t("taskspanel.download"), delete: t("taskspanel.delete"), "storage-scan": t("taskspanel.storage_scan"), settings: t("taskspanel.settings"), routing: t("taskspanel.routing"), "queue-error": t("taskspanel.task_queue") });
  let cancelTaskId = $state("");
  let deleteOrphanPath = $state("");
</script>

<ListCard label={t("modelmanager.history")} count={m.tasks.length} height={m.orphans.length ? "42dvh" : "60dvh"} fill>
  {#each m.tasks as task (task.id)}
    <div class="space-y-1 px-3 py-2 wrap-anywhere">
      <div class="flex flex-wrap items-center gap-3">
        <strong class="min-w-32 flex-1">{kinds[task.kind]} · {taskTitle(task.title)}</strong>
        {t(taskStates[task.state])}
        {#if active(task) && !task.committing}
          {#if task.kind === "download"}
            <Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.pause(task.id)}>{t("taskspanel.pause")}</Button>
          {/if}
          <Button size="sm" variant="outline" disabled={m.loading} onclick={() => (cancelTaskId = task.id)}>{t("taskspanel.cancel")}</Button>
        {/if}
        {#if task.kind === "download" && (task.state === "paused" || task.state === "cancelled" || task.state === "failed" || task.state === "interrupted")}
          <Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.resume(task.id)}>{t("taskspanel.resume")}</Button>
        {/if}
        {#if task.kind === "move" && task.state === "interrupted"}
          <Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.retryMove(task.id)}>{t("taskspanel.retry_move")}</Button>
        {/if}
        {#if task.kind === "move" && task.moveFinishAvailable}
          <Button size="sm" variant="outline" disabled={m.loading || active(task)} onclick={() => m.finishMove(task.id)}>{t("taskspanel.finish_move")}</Button>
        {/if}
      </div>
      {#if task.bytesTotal > 0}
        <progress class="w-full accent-primary" aria-label={taskTitle(task.title)} value={task.bytesDone} max={task.bytesTotal}
        ></progress>
        <p class="text-xs text-muted-foreground">{progressLabel(task)}</p>
      {/if}
      {#if task.message}<p>{taskMessage(task.message)}</p>{/if}
      {#if task.warning}<p class="text-amber-700 dark:text-amber-400">{taskMessage(task.warning)}</p>{/if}
      {#if task.error}<p class="text-destructive">{task.error}</p>{/if}
      {#if task.kind === "move" && task.state === "done" && task.result?.path}
        <p>{t("taskspanel.new_path")} <code>{task.result.path}</code></p>
      {/if}
      {#if task.result?.backup}<p>{t("taskspanel.configuration_backup")} <code>{task.result.backup}</code></p>{/if}
    </div>
  {:else}<p class="p-4 text-muted-foreground">{t("taskspanel.no_tasks_in_this_server_session")}</p>{/each}
</ListCard>

{#if m.orphans.length}
  <div class="mt-3">
    <ListCard label={t("taskspanel.partial_files_without_an_active_task")} count={m.orphans.length} height="32dvh">
      {#each m.orphans as part (part.path)}
        <div class="flex flex-wrap items-center gap-3 px-3 py-2 text-sm">
          <code class="min-w-0 flex-1 break-all">{part.path}</code>
          <span>{bytes(part.size)}</span>
          {#if part.resumable && part.taskId}<Button size="sm" variant="outline" disabled={m.loading} onclick={() => m.resume(part.taskId!)}>{t("taskspanel.resume")}</Button>{/if}
          <Button size="sm" variant="outline" disabled={m.loading} onclick={() => (deleteOrphanPath = part.path)}>{t("taskspanel.delete")}</Button>
        </div>
      {/each}
    </ListCard>
  </div>
{/if}

<Dialog.Root bind:open={() => !!cancelTaskId, (open) => { if (!open) cancelTaskId = ""; }}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("taskspanel.cancel_download")}</Dialog.Title>
      <Dialog.Description>{t("taskspanel.choose_whether_to_keep_or_delete_the_downloaded_partial_file")}</Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" disabled={m.loading} onclick={() => (cancelTaskId = "")}>{t("taskspanel.keep_downloading")}</Button>
      <Button variant="outline" disabled={m.loading} onclick={async () => { const id = cancelTaskId; cancelTaskId = ""; await m.cancel(id, false); }}>{t("taskspanel.cancel_keep_partial")}</Button>
      <Button variant="destructive" disabled={m.loading} onclick={async () => { const id = cancelTaskId; cancelTaskId = ""; await m.cancel(id, true); }}>{t("taskspanel.cancel_and_delete_partial")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={() => !!deleteOrphanPath, (open) => { if (!open) deleteOrphanPath = ""; }}>
  <Dialog.Content>
    <Dialog.Header><Dialog.Title>{t("taskspanel.delete_partial_file")}</Dialog.Title><Dialog.Description class="break-all">{deleteOrphanPath}</Dialog.Description></Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" disabled={m.loading} onclick={() => (deleteOrphanPath = "")}>{t("taskspanel.keep_file")}</Button>
      <Button variant="destructive" disabled={m.loading} onclick={async () => { const path = deleteOrphanPath; deleteOrphanPath = ""; await m.deleteOrphan(path); }}>{t("taskspanel.delete_partial")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={() => !!m.revisionPrompt, (open) => { if (!open) m.revisionPrompt = undefined; }}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("taskspanel.repository_revision_changed")}</Dialog.Title>
      <Dialog.Description>{t("taskspanel.the_saved_download_is_pinned_to_its_original_revision_the_repository_n")} {m.revisionPrompt?.sha}{t("taskspanel.choose_which_version_to_resume")}</Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" disabled={m.loading} onclick={() => (m.revisionPrompt = undefined)}>{t("taskspanel.not_now")}</Button>
      <Button variant="outline" disabled={m.loading} onclick={() => m.resume(m.revisionPrompt!.id, "pinned")}>{t("taskspanel.resume_pinned_version")}</Button>
      <Button disabled={m.loading} onclick={() => m.resume(m.revisionPrompt!.id, "latest")}>{t("taskspanel.use_latest_version")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
