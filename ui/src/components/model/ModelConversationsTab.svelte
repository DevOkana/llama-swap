<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Trash2 } from "@lucide/svelte";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as Table from "$lib/components/ui/table/index.js";
  import { Button } from "$lib/components/ui/button";
  import { bytes } from "$lib/manager";
  import type { SavedContexts } from "../../lib/types";
  import { formatAbsoluteTime, formatRelativeTime, formatTokenCount, formatUptime } from "../../lib/format";
  import { deleteSavedContexts, fetchSavedContexts } from "../../stores/manualPlacement";

  let { modelId }: { modelId: string } = $props();

  let status = $state<SavedContexts | null>(null);
  let error = $state("");
  let deleting = $state(false);
  let confirming = $state(false);
  // Copies are only named when there is more than one.
  let copies = $derived([...new Set(status?.slots.map((slot) => slot.instance))]);

  // A response asked for before a deletion must not bring the deleted back.
  let latest = 0;

  async function refresh() {
    const asked = ++latest;
    try {
      const next = await fetchSavedContexts(modelId);
      if (asked !== latest) return;
      status = next;
      error = "";
    } catch (e) {
      if (asked !== latest) return;
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function remove(conversation?: string) {
    deleting = true;
    try {
      await deleteSavedContexts(modelId, conversation);
      confirming = false;
      await refresh();
    } catch (e) {
      confirming = false;
      await refresh();
      error = e instanceof Error ? e.message : String(e);
    } finally {
      deleting = false;
    }
  }

  $effect(() => {
    void refresh();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible" && !deleting) void refresh();
    }, 3000);
    return () => clearInterval(timer);
  });
</script>

{#snippet figure(label: string, value: string, title?: string)}
  <div {title}>
    <dt class="text-muted-foreground text-xs">{label}</dt>
    <dd class="text-sm font-semibold tabular-nums">{value}</dd>
  </div>
{/snippet}

{#snippet client(name?: string)}
  <span class="block max-w-[16rem] truncate" title={name}>{name || "—"}</span>
{/snippet}

<div class="flex flex-col gap-3">
  <p class="text-muted-foreground text-xs">{t("modelconversations.hint")}</p>
  {#if error}<p role="alert" class="text-destructive text-sm wrap-anywhere">{error}</p>{/if}
  {#if status}
    <dl class="flex flex-wrap gap-x-8 gap-y-2">
      {@render figure(t("modelconversations.disk_used"), `${bytes(status.usedBytes)} / ${bytes(status.limitBytes)}`)}
      {@render figure(t("modelconversations.restored"), String(status.restores), t("modelconversations.since_start"))}
      {@render figure(t("modelconversations.gained"), formatUptime(status.gainedMs), t("modelconversations.since_start"))}
    </dl>

    <Card.Root class="gap-0 overflow-hidden py-0">
      <Card.Header class="border-b px-4 py-2">
        <Card.Title class="text-sm font-semibold">{t("modelconversations.on_gpu")}</Card.Title>
      </Card.Header>
      <Card.Content class="p-0">
        {#if status.slots.length === 0}
          <p class="text-muted-foreground p-3 text-sm">{t("modelconversations.not_loaded")}</p>
        {:else}
          <Table.Root aria-label={t("modelconversations.on_gpu")}>
            <Table.Header>
              <Table.Row>
                <Table.Head>{t("modelconversations.slot")}</Table.Head>
                <Table.Head>{t("modelconversations.conversation")}</Table.Head>
                <Table.Head>{t("modelconversations.client")}</Table.Head>
                <Table.Head class="text-right">{t("modelconversations.tokens")}</Table.Head>
                <Table.Head>{t("modelconversations.state")}</Table.Head>
              </Table.Row>
            </Table.Header>
            <Table.Body>
              {#each status.slots as slot (`${slot.instance}/${slot.slot}`)}
                <Table.Row>
                  <Table.Cell title={slot.instance}>{copies.length > 1 ? `${copies.indexOf(slot.instance) + 1}.` : ""}{slot.slot + 1}</Table.Cell>
                  <Table.Cell class="font-mono text-xs">{slot.conversation ?? "—"}</Table.Cell>
                  <Table.Cell>{@render client(slot.client)}</Table.Cell>
                  <Table.Cell class="text-right tabular-nums">{slot.tokens ? formatTokenCount(slot.tokens) : "—"}</Table.Cell>
                  <Table.Cell>{t(slot.busy ? "modelconversations.busy" : slot.conversation ? "modelconversations.idle" : "modelconversations.free")}</Table.Cell>
                </Table.Row>
              {/each}
            </Table.Body>
          </Table.Root>
        {/if}
      </Card.Content>
    </Card.Root>

    <Card.Root class="gap-0 overflow-hidden py-0">
      <Card.Header class="flex items-center justify-between border-b px-4 py-2">
        <Card.Title class="text-sm font-semibold">{t("modelconversations.on_disk")}</Card.Title>
        {#if status.saved.length}
          <Button variant="outline" size="sm" disabled={deleting} onclick={() => (confirming = true)}>{t("modelconversations.delete_all")}</Button>
        {/if}
      </Card.Header>
      <Card.Content class="p-0">
        {#if status.saved.length === 0}
          <p class="text-muted-foreground p-3 text-sm">{t("modelconversations.none_saved")}</p>
        {:else}
          <Table.Root aria-label={t("modelconversations.on_disk")}>
            <Table.Header>
              <Table.Row>
                <Table.Head>{t("modelconversations.conversation")}</Table.Head>
                <Table.Head>{t("modelconversations.client")}</Table.Head>
                <Table.Head class="text-right">{t("modelconversations.tokens")}</Table.Head>
                <Table.Head class="text-right">{t("modelconversations.size")}</Table.Head>
                <Table.Head>{t("modelconversations.saved_at")}</Table.Head>
                <Table.Head></Table.Head>
              </Table.Row>
            </Table.Header>
            <Table.Body>
              {#each status.saved as item (item.conversation)}
                <Table.Row>
                  <Table.Cell class="font-mono text-xs">{item.conversation}</Table.Cell>
                  <Table.Cell>{@render client(item.client)}</Table.Cell>
                  <Table.Cell class="text-right tabular-nums">{formatTokenCount(item.tokens)}</Table.Cell>
                  <Table.Cell class="text-right tabular-nums">{bytes(item.bytes)}</Table.Cell>
                  <Table.Cell title={formatAbsoluteTime(item.savedAt)}>{formatRelativeTime(item.savedAt)}</Table.Cell>
                  <Table.Cell class="text-right">
                    <Button variant="ghost" size="icon-sm" disabled={deleting} aria-label={t("modelconversations.delete", { id: item.conversation })} onclick={() => remove(item.conversation)}>
                      <Trash2 aria-hidden="true" />
                    </Button>
                  </Table.Cell>
                </Table.Row>
              {/each}
            </Table.Body>
          </Table.Root>
        {/if}
      </Card.Content>
    </Card.Root>
  {/if}
</div>

<Dialog.Root bind:open={confirming}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("modelconversations.delete_all_title")}</Dialog.Title>
      <Dialog.Description>{t("modelconversations.delete_all_text")}</Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" disabled={deleting} onclick={() => (confirming = false)}>{t("modelconversations.cancel")}</Button>
      <Button variant="destructive" disabled={deleting} onclick={() => remove()}>{t("modelconversations.delete_all")}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
