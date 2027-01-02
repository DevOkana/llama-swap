<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { onMount, untrack } from "svelte";
  import { querystring, replace } from "svelte-spa-router";
  import { KeyRound, Lock, RefreshCw } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Tabs, TabsContent, TabsList, TabsTrigger } from "$lib/components/ui/tabs";
  import { ManagerStore, provideManager } from "$lib/managerStore.svelte";
  import { gpuVramSummary } from "$lib/manager";
  import LoginDialog from "../components/manager/LoginDialog.svelte";
  import SearchPanel from "../components/manager/SearchPanel.svelte";
  import RepoPanel from "../components/manager/RepoPanel.svelte";
  import LocalPanel from "../components/manager/LocalPanel.svelte";
  import TasksPanel from "../components/manager/TasksPanel.svelte";
  import ModelEditor from "../components/manager/ModelEditor.svelte";
  import RegisteredPanel from "../components/manager/RegisteredPanel.svelte";
  import ScrollRegion from "../components/manager/ScrollRegion.svelte";
  import Message from "../components/manager/Message.svelte";

  const m = provideManager(new ManagerStore());
  onMount(() => m.mount());

  $effect(() => {
    const tab = m.tab;
    untrack(() => { if (tab && m.status) void m.update(); });
  });

  let linked = $state({ id: "", at: "" });
  // "#/manager?edit=<model>" opens that model's settings once signed in, at the
  // second copy or, with "&at=contexts", at the saved contexts.
  $effect(() => {
    const query = new URLSearchParams($querystring);
    const id = query.get("edit");
    if (!id || !m.status || m.loading) return;
    untrack(() => {
      m.tab = "registered";
      linked = { id, at: query.get("at") === "contexts" ? "ram-contexts-switch" : "second-copy-switch" };
      void replace("/manager");
      void m.edit(id);
    });
  });
</script>

<div data-fill-page class="min-w-0 space-y-3 text-sm tabular-nums wrap-anywhere">
  <header class="flex flex-wrap items-center justify-between gap-3">
    <div class="min-w-0 flex-1">
      {#if m.status}
        <div class="text-muted-foreground">
          {gpuVramSummary(m.status.gpus?.length ?? 0, m.status.vramGiB, m.status.vramSource === "detected" ? "auto" : "configured")} · {m.status.ramGiB} GiB RAM{m
            .status.ramSource === "detected"
            ? " (auto)"
            : ""}
          {#if (m.status.running?.length ?? 0) > 4}
            <details>
              <summary class="cursor-pointer">{t("routercard.loaded_models")} {m.status.running?.length}</summary>
              <ScrollRegion label={t("routercard.loaded_models")} height="20dvh" rowsClass="rounded-md border p-2">
                {m.status.running?.join(", ")}
              </ScrollRegion>
            </details>
          {:else}
            · {m.status.running?.length ? t("modelmanager.loaded", { models: m.status.running.join(", ") }) : t("modelmanager.no_models_loaded")}
          {/if}
        </div>
      {/if}
    </div>
    {#if m.status}
      <div class="flex gap-1">
        <Button size="icon-sm" variant="outline" aria-label={t("modelmanager.refresh")} title={t("modelmanager.refresh")} disabled={m.loading || m.refreshing} onclick={() => m.update()}>
          <RefreshCw class={m.refreshing ? "animate-spin" : ""} />
        </Button>
        <Button size="sm" variant="ghost" disabled={m.loading} onclick={() => m.lock()}><Lock />{t("modelmanager.lock")}</Button>
      </div>
    {:else if !m.disabled}
      <Button disabled={m.loading} onclick={() => (m.login = true)}><KeyRound />{t("modelmanager.sign_in")}</Button>
    {/if}
  </header>
  {#if !m.login && !m.action && !m.editor}<Message />{/if}
  {#if m.refreshErrors[m.tab]}<p role="alert" class="text-destructive">{m.refreshErrors[m.tab]}</p>{/if}
  {#if m.status}
    <Tabs bind:value={m.tab}>
      <TabsList variant="line" class="h-auto! max-w-full justify-start overflow-x-auto py-1.5">
        <TabsTrigger value="search">{t("modelmanager.hugging_face")}</TabsTrigger>
        <TabsTrigger value="local">{t("modelmanager.local", { count: m.models.length })}</TabsTrigger>
        <TabsTrigger value="registered">{t("modelmanager.registered")}</TabsTrigger>
        <TabsTrigger value="tasks">{t("modelmanager.tasks")} {m.running.length ? "(" + m.running.length + ")" : ""}</TabsTrigger>
      </TabsList>
      <TabsContent value="search" class="min-w-0">
        {#if m.repo}<RepoPanel repo={m.repo} />{:else}<SearchPanel />{/if}
      </TabsContent>
      <TabsContent value="local" class="min-w-0"><LocalPanel /></TabsContent>
      <TabsContent value="registered" class="min-w-0"><RegisteredPanel /></TabsContent>
      <TabsContent value="tasks" class="min-w-0"><TasksPanel /></TabsContent>
    </Tabs>
  {/if}
</div>
{#if m.login}<LoginDialog />{/if}
{#if m.editor}{#key m.editor}<ModelEditor form={m.editor} startAt={linked.id === m.editor.id ? linked.at : ""} />{/key}{/if}
