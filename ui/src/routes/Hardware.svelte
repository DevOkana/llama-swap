<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { onMount } from "svelte";
  import { fetchPerformance } from "../stores/api";
  import { latestUsage, type Usage } from "../lib/hardwareUsage";
  import StorageMeter from "../components/StorageMeter.svelte";
  import { getHardware, type HardwareResponse } from "../stores/api";
  import type { HardwareAccelerator, HardwareSnapshot } from "../lib/types";
  import { formatCapacity } from "../lib/format";
  import { copyText } from "../lib/clipboard";
  import { Check, Copy } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Tabs, TabsContent, TabsList, TabsTrigger } from "$lib/components/ui/tabs/index.js";
  import ManualPlacementPanel from "../components/ManualPlacementPanel.svelte";

  let hardware = $state<HardwareResponse | null>(null);
  let loading = $state(true);
  let error = $state("");
  let copied = $state(false);
  let usage = $state<Usage>({ gpu: {}, power: {} });

  onMount(() => {
    getHardware()
      .then((h) => (hardware = h))
      .catch((cause) => (error = cause instanceof Error ? cause.message : t("hardware.hardware_detection_unavailable")))
      .finally(() => (loading = false));
    const controller = new AbortController();
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      try {
        const p = await fetchPerformance(undefined, AbortSignal.any([controller.signal, AbortSignal.timeout(10000)]));
        usage = p ? latestUsage(p) : { gpu: {}, power: {} };
      } catch {
        usage = { gpu: {}, power: {} };
      } finally {
        if (!stopped) timer = setTimeout(poll, 5000);
      }
    };
    void poll();
    return () => { stopped = true; controller.abort(); clearTimeout(timer); };
  });
  const gib = (bytes: number | undefined) => (bytes === undefined ? "—" : bytes === 0 ? "0 B" : formatCapacity(bytes));
  const source = (s: string) => (s === "config" ? t("hardware.set_in_config") : t("hardware.auto"));

  function shown(value: string | number | null | undefined): string {
    return value === null || value === undefined || value === "" ? t("hardware.not_detected") : String(value);
  }

  function titleCase(value: string): string {
    return value.replaceAll("_", " ").replace(/\b\w/g, (letter) => letter.toUpperCase());
  }

  function osLabel(snapshot: HardwareSnapshot): string {
    return [snapshot.operating_system.name ?? titleCase(snapshot.operating_system.family), snapshot.operating_system.version]
      .filter(Boolean)
      .join(" ");
  }

  function systemLabel(snapshot: HardwareSnapshot): string {
    const device = [snapshot.system.vendor, snapshot.system.model].filter(Boolean).join(" ");
    if (!device) return t("hardware.not_detected");
    return snapshot.system.family ? `${device} (${snapshot.system.family})` : device;
  }

  function acceleratorTitle(accelerator: HardwareAccelerator): string {
    return accelerator.model ?? `${titleCase(accelerator.kind)} ${accelerator.index + 1}`;
  }

  function environmentLabel(snapshot: HardwareSnapshot): string {
    return `${titleCase(snapshot.environment.kind)}${snapshot.environment.name ? ` (${snapshot.environment.name})` : ""}${snapshot.environment.version ? ` ${snapshot.environment.version}` : ""}`;
  }

  function driverLabel(accelerator: HardwareAccelerator): string {
    return accelerator.driver
      ? [accelerator.driver.name, accelerator.driver.version].filter(Boolean).join(" ") || t("hardware.not_detected")
      : t("hardware.not_detected");
  }

  function powerLabel(accelerator: HardwareAccelerator): string {
    if (accelerator.power_limit_watts !== null) return `${accelerator.power_limit_watts} W`;
    if (accelerator.nominal_power_watts !== null) return t("hardware.nominal_soc", { watts: accelerator.nominal_power_watts });
    return t("hardware.not_detected");
  }

  function acceleratorSummary(accelerator: HardwareAccelerator): string[] {
    return [
      `Accelerator ${accelerator.index + 1}: ${acceleratorTitle(accelerator)}`,
      t("hardware.summary_type", { value: titleCase(accelerator.kind) }),
      t("hardware.summary_vendor", { value: shown(accelerator.vendor) }),
      t("hardware.summary_architecture", { value: shown(accelerator.architecture) }),
      `  Memory: ${accelerator.memory.capacity_bytes ? formatCapacity(accelerator.memory.capacity_bytes) : t("hardware.not_detected")} (${titleCase(accelerator.memory.kind)})`,
      t("hardware.summary_driver", { value: driverLabel(accelerator) }),
      t("hardware.summary_power", { value: powerLabel(accelerator) }),
    ];
  }

  function hardwareSummary(snapshot: HardwareSnapshot): string {
    const acceleratorLines = snapshot.accelerators.length === 0
      ? [t("hardware.no_accelerators_were_detected_or_exposed_to_this_process")]
      : snapshot.accelerators.flatMap((accelerator, index) => [
          ...(index > 0 ? [""] : []),
          ...acceleratorSummary(accelerator),
        ]);

    return [
      t("hardware.hardware_summary"),
      "",
      t("hardware.system"),
      t("hardware.summary_operating_system", { value: osLabel(snapshot) }),
      t("hardware.summary_device", { value: systemLabel(snapshot) }),
      t("hardware.summary_kernel", { value: shown(snapshot.operating_system.kernel) }),
      t("hardware.summary_architecture", { value: snapshot.architecture.name }),
      t("hardware.summary_environment", { value: environmentLabel(snapshot) }),
      t("hardware.summary_system_memory", { value: formatCapacity(snapshot.memory.capacity_bytes) }),
      "",
      "CPU",
      t("hardware.summary_model", { value: shown(snapshot.cpu.model) }),
      t("hardware.summary_vendor", { value: shown(snapshot.cpu.vendor) }),
      t("hardware.summary_sockets", { value: shown(snapshot.cpu.socket_count) }),
      t("hardware.summary_physical_cores", { value: shown(snapshot.cpu.physical_core_count) }),
      t("hardware.summary_logical_threads", { value: shown(snapshot.cpu.logical_thread_count) }),
      "",
      t("hardware.accelerators_count", { count: snapshot.accelerators.length }),
      ...acceleratorLines,
    ].join("\n");
  }

  let summary = $derived(hardware ? hardwareSummary(hardware) : "");

  async function copySummary() {
    if (await copyText(summary)) {
      copied = true;
      window.setTimeout(() => (copied = false), 2000);
    }
  }
</script>

<div class="p-2">
  <div class="mt-4 mb-4">
    <h3 class="text-lg font-semibold">{t("hardware.hardware")}</h3>
    <p class="text-sm text-muted-foreground">
      {t("hardware.experimental")} <a
        class="underline hover:text-foreground"
        href="https://github.com/mostlygeek/llama-swap/issues/977">{t("hardware.issue_977")}</a
      >.
    </p>
  </div>

  <ManualPlacementPanel view="hardware" />

  {#if loading}
    <div class="rounded-lg border p-6 text-sm text-muted-foreground">{t("hardware.loading_hardware_profile")}</div>
  {:else if error || !hardware}
    <div class="rounded-lg border border-destructive/50 p-6">
      <h4 class="font-semibold">{t("hardware.hardware_detection_unavailable")}</h4>
      <p class="mt-1 text-sm text-muted-foreground">{error || t("hardware.no_hardware_snapshot_was_captured_at_startup")}</p>
    </div>
  {:else}
    <Tabs value="overview">
      <TabsList variant="line">
        <TabsTrigger value="overview">{t("hardware.overview")}</TabsTrigger>
        <TabsTrigger value="summary">{t("hardware.text")}</TabsTrigger>
      </TabsList>

      <TabsContent value="overview" class="mt-4">
        <div class="grid gap-4 lg:grid-cols-2">
          <section class="rounded-lg border p-4">
            <h4 class="mb-3 text-sm font-semibold text-muted-foreground">{t("hardware.system")}</h4>
            <dl class="grid grid-cols-[minmax(8rem,auto)_1fr] gap-x-4 gap-y-2 text-sm">
              <dt class="text-muted-foreground">{t("hardware.operating_system")}</dt><dd>{osLabel(hardware)}</dd>
              <dt class="text-muted-foreground">{t("hardware.device")}</dt><dd>{systemLabel(hardware)}</dd>
              <dt class="text-muted-foreground">{t("hardware.kernel")}</dt><dd>{shown(hardware.operating_system.kernel)}</dd>
              <dt class="text-muted-foreground">{t("hardware.architecture")}</dt><dd>{hardware.architecture.name}</dd>
              <dt class="text-muted-foreground">{t("hardware.environment")}</dt><dd>{environmentLabel(hardware)}</dd>
              <dt class="text-muted-foreground">{t("hardware.system_memory")}</dt><dd>{formatCapacity(hardware.memory.capacity_bytes)}</dd>
              <dt class="text-muted-foreground">{t("hardware.in_use")}</dt><dd>{gib(usage.memUsed)}</dd>
              {#if hardware.managerLimits}
                <dt class="text-muted-foreground">{t("hardware.model_manager")}</dt>
                <dd>{hardware.managerLimits.ramGiB} GiB RAM ({source(hardware.managerLimits.ramSource)})</dd>
              {/if}
            </dl>
          </section>

          <section class="rounded-lg border p-4">
            <h4 class="mb-3 text-sm font-semibold text-muted-foreground">CPU</h4>
            <dl class="grid grid-cols-[minmax(8rem,auto)_1fr] gap-x-4 gap-y-2 text-sm">
              <dt class="text-muted-foreground">{t("hardware.model")}</dt><dd>{shown(hardware.cpu.model)}</dd>
              <dt class="text-muted-foreground">{t("hardware.vendor")}</dt><dd>{shown(hardware.cpu.vendor)}</dd>
              <dt class="text-muted-foreground">{t("hardware.sockets")}</dt><dd>{shown(hardware.cpu.socket_count)}</dd>
              <dt class="text-muted-foreground">{t("hardware.physical_cores")}</dt><dd>{shown(hardware.cpu.physical_core_count)}</dd>
              <dt class="text-muted-foreground">{t("hardware.logical_threads")}</dt><dd>{shown(hardware.cpu.logical_thread_count)}</dd>
            </dl>
          </section>
        </div>

        <section class="mt-4 rounded-lg border p-4">
          <div class="mb-3 flex items-baseline justify-between gap-4">
            <h4 class="text-sm font-semibold text-muted-foreground">{t("hardware.accelerators")}</h4>
            <span class="text-xs text-muted-foreground"
              >{t("hardware.detected", { count: hardware.accelerators.length })}{#if hardware.managerLimits}{t("hardware.manager_card_limit", { limit: `${hardware.accelerators.length > 1 ? `${hardware.accelerators.length} × ` : ""}${hardware.managerLimits.vramGiB}`, source: source(hardware.managerLimits.vramSource) })}{/if}</span
            >
          </div>
          {#if hardware.accelerators.length === 0}
            <p class="text-sm text-muted-foreground">{t("hardware.no_accelerators_were_detected_or_exposed_to_this_process")}</p>
          {:else}
            <div class="grid gap-3 lg:grid-cols-2 2xl:grid-cols-3">
              {#each hardware.accelerators as accelerator (accelerator.index)}
                <article class="rounded-md border bg-muted/20 p-3">
                  <div class="mb-3">
                    <h5 class="font-medium">{acceleratorTitle(accelerator)}</h5>
                    <p class="text-xs text-muted-foreground">{shown(accelerator.vendor)} · {titleCase(accelerator.kind)}</p>
                  </div>
                  <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 text-sm">
                    <dt class="text-muted-foreground">{t("hardware.architecture")}</dt><dd>{shown(accelerator.architecture)}</dd>
                    <dt class="text-muted-foreground">{t("hardware.memory")}</dt>
                    <dd>{accelerator.memory.capacity_bytes ? formatCapacity(accelerator.memory.capacity_bytes) : t("hardware.not_detected")} ({titleCase(accelerator.memory.kind)})</dd>
                    <dt class="text-muted-foreground">{t("hardware.in_use")}</dt>
                    <dd>
                      {gib(usage.gpu[accelerator.index])}{#if usage.gpu[accelerator.index] !== undefined && accelerator.memory.capacity_bytes}
                        ({Math.round((usage.gpu[accelerator.index] / accelerator.memory.capacity_bytes) * 100)}%){/if}
                    </dd>
                    <dt class="text-muted-foreground">{t("hardware.driver")}</dt><dd>{driverLabel(accelerator)}</dd>
                    <dt class="text-muted-foreground">{t("hardware.power")}</dt>
                    <dd>
                      {#if usage.power[accelerator.index] !== undefined}{t("hardware.power_of", { used: Math.round(usage.power[accelerator.index]), total: powerLabel(accelerator) })}{:else}{powerLabel(accelerator)}{/if}
                    </dd>
                  </dl>
                </article>
              {/each}
            </div>
          {/if}
        </section>

        {#if hardware.storage?.length}
          <section class="mt-4 rounded-lg border p-4">
            <h4 class="mb-3 text-sm font-semibold text-muted-foreground">{t("hardware.storage")}</h4>
            <div class="grid gap-3 lg:grid-cols-2 2xl:grid-cols-3">
              {#each hardware.storage as mount (mount.path)}
                <article class="min-w-0 rounded-md border bg-muted/20 p-3">
                  <div class="flex items-center gap-2 text-sm font-medium">
                    <span class="break-all">{mount.path}</span>
                    {#if mount.kind}
                      <span class="rounded border px-1.5 text-xs">{mount.kind.toUpperCase()}</span>
                    {/if}
                  </div>
                  <p class="mb-1 break-all text-xs text-muted-foreground">{mount.device} · {mount.fstype}</p>
                  {#if mount.totalBytes > 0}
                    <StorageMeter freeBytes={mount.freeBytes} totalBytes={mount.totalBytes} showUsed />
                  {:else}
                    <span class="text-xs text-muted-foreground">{t("hardware.usage_unavailable")}</span>
                  {/if}
                </article>
              {/each}
            </div>
          </section>
        {/if}
      </TabsContent>

      <TabsContent value="summary" class="mt-4">
        <section class="rounded-lg border p-4">
          <div class="mb-3 flex items-center justify-between gap-4">
            <p class="text-sm text-muted-foreground">{t("hardware.plain_text_formatted_for_sharing_in_bug_reports_and_support_requests")}</p>
            <Button variant="outline" size="sm" onclick={copySummary} title={t("hardware.copy_hardware_summary")}>
              {#if copied}
                <Check /> {t("hardware.copied")}
              {:else}
                <Copy /> {t("hardware.copy")}
              {/if}
            </Button>
          </div>
          <textarea
            class="min-h-112 w-full resize-y rounded-md border bg-muted/20 p-3 font-mono text-sm leading-5"
            aria-label={t("hardware.hardware_text_summary")}
            readonly
            value={summary}
          ></textarea>
        </section>
      </TabsContent>
    </Tabs>
  {/if}
</div>
