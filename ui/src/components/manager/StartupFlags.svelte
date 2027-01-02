<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { Plus, Trash2 } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as Switch from "$lib/components/ui/switch";
  import type { SettingsStore } from "$lib/managerSettingsStore.svelte";
  import SettingsActions from "./SettingsActions.svelte";
  let { m }: { m: SettingsStore } = $props();
  const startup = $derived(m.response?.startup);
  const rows = $derived(startup ? [
    ["-config", "LLAMA_SWAP_CONFIG", startup.config],
    ["-config-dir", "LLAMA_SWAP_CONFIG_DIR", startup.configDir],
    ["-listen", "LLAMA_SWAP_LISTEN", startup.listen],
    ["-tls-cert-file", "LLAMA_SWAP_TLS_CERT_FILE", startup.tlsCertFile],
    ["-tls-key-file", "LLAMA_SWAP_TLS_KEY_FILE", startup.tlsKeyFile],
    ["-listen-tailcat", "LLAMA_SWAP_LISTEN_TAILCAT", startup.listenTailcat],
  ] : []);
  const port = (address: string) => address.slice(address.lastIndexOf(":") + 1);
  const closesThisPage = $derived(
    !!location.port && port(startup?.listen ?? "") !== location.port &&
    !!m.response?.startupOptions?.extraListen.some((address) => port(address) === location.port) &&
    !m.startupDraft?.extraListen.some((address) => port(address) === location.port),
  );
</script>

<form
  class="min-w-0 space-y-4 rounded-lg border p-4"
  onsubmit={(e) => {
    e.preventDefault();
    void m.saveStartup();
  }}
>
  {#if m.startupDraft}
    {@const draft = m.startupDraft}
    <fieldset disabled={m.loading || m.waiting} class="min-w-0 space-y-4 disabled:opacity-70">
      <p class="text-xs text-muted-foreground">{t("startupflags.live_help")}</p>
      <section class="space-y-2" aria-labelledby="startup-addresses">
        <div class="flex items-center justify-between gap-2">
          <h5 id="startup-addresses" class="pb-0 font-medium">{t("startupflags.addresses")}</h5>
          <Button size="sm" variant="outline" onclick={() => draft.extraListen.push("")}><Plus />{t("startupflags.add_address")}</Button>
        </div>
        <ul class="divide-y rounded-md border">
          <li class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
            <span class="min-w-0 flex-1 font-mono wrap-anywhere">{startup?.listen}</span>
            <span class="text-xs text-muted-foreground">{t("startupflags.always_open")}</span>
          </li>
          {#each draft.extraListen as address, i (i)}
            {@const status = m.response?.extraListeners?.find((listener) => listener.address === address)}
            <li class="space-y-1 px-3 py-2">
              <div class="flex items-center gap-3">
                <Input class="h-8 min-w-0 flex-1 font-mono" placeholder="127.0.0.1:9000" aria-label={t("startupflags.extra_address", { number: i + 1 })}
                  aria-describedby="startup-address-help" bind:value={draft.extraListen[i]} />
                <span class="text-xs text-muted-foreground">{status ? (status.open ? t("startupflags.open") : "") : t("startupflags.unsaved")}</span>
                <Button size="icon-sm" variant="ghost" class="text-destructive" aria-label={t("startupflags.remove_address", { address: address || i + 1 })}
                  onclick={() => draft.extraListen.splice(i, 1)}><Trash2 /></Button>
              </div>
              {#if status && !status.open}<p role="status" class="text-xs text-destructive wrap-anywhere">{t("startupflags.not_open", { error: status.error ?? "" })}</p>{/if}
            </li>
          {/each}
        </ul>
        <p id="startup-address-help" class="text-xs text-muted-foreground">{t("startupflags.address_help")}</p>
        {#if closesThisPage}<p role="alert" class="text-xs text-amber-700 dark:text-amber-400">{t("startupflags.in_use_here", { port: location.port })}</p>{/if}
      </section>
      <div class="flex items-start justify-between gap-4 border-t pt-4">
        <div>
          <label for="startup-watch">{t("startupflags.watch")}</label>
          {#if startup?.watchConfig}<p class="text-xs text-muted-foreground">{t("startupflags.watch_fixed")}</p>{/if}
        </div>
        <Switch.Root id="startup-watch" disabled={startup?.watchConfig} checked={startup?.watchConfig || draft.watchConfig} onCheckedChange={(on) => (draft.watchConfig = on)} />
      </div>
    </fieldset>
  {/if}
  <section class="min-w-0 space-y-2 border-t pt-4" aria-labelledby="manager-startup-title">
    <h5 id="manager-startup-title" class="pb-0 font-medium">{t("startupflags.fixed")}</h5>
    <p class="text-xs text-muted-foreground">
      {t("startupflags.read_only_change_these_flags_in_the_systemd_unit_or_container_settings")}
    </p>
    <div class="overflow-x-auto">
      <table class="w-full text-left text-xs">
        <thead class="text-muted-foreground">
          <tr><th class="py-1 font-normal">{t("startupflags.flag")}</th><th class="hidden px-2 font-normal sm:table-cell">{t("startupflags.docker_env")}</th><th class="font-normal">{t("startupflags.value")}</th></tr>
        </thead>
        <tbody class="divide-y">
          {#each rows as [flag, env, value] (flag)}
            <tr>
              <td class="py-1 pr-2 font-mono whitespace-nowrap">{flag}</td>
              <td class="hidden px-2 font-mono whitespace-nowrap text-muted-foreground sm:table-cell">{env}</td>
              <td class="font-mono wrap-anywhere">{value || "—"}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </section>
  <SettingsActions {m} part="startup" />
</form>
