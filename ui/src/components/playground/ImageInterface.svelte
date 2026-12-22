<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { hasListedModels } from "../../stores/api";
  import { persistentStore } from "../../stores/persistent";
  import { createPlaygroundInterface } from "../../lib/playgroundInterface";
  import { generateImage } from "../../lib/imageApi";
  import { generateSdImage, fetchSdLoras } from "../../lib/sdApi";
  import { playgroundStores } from "../../stores/playgroundActivity";
  import ModelSelector from "./ModelSelector.svelte";
  import ExpandableTextarea from "./ExpandableTextarea.svelte";
  import EmptyState from "../EmptyState.svelte";
  import type { ImageApiMode, SdApiLora, SdApiLoraRef } from "../../lib/types";
  import { isSubmitEnter } from "../../lib/ime";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Textarea } from "$lib/components/ui/textarea/index.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Download, X } from "@lucide/svelte";

  const iface = createPlaygroundInterface("playground-image-model", playgroundStores.imageGenerating);
  const selectedModelStore = iface.selectedModel;
  const busyStore = iface.busy;
  const error = iface.error;
  const selectedSizeStore = persistentStore<string>("playground-image-size", "1024x1024");
  const apiModeStore = persistentStore<ImageApiMode>("playground-image-api-mode", "openai");

  // SDAPI persistent settings
  const sdNegativePromptStore = persistentStore<string>("playground-sdapi-negative-prompt", "");
  const sdStepsStore = persistentStore<number>("playground-sdapi-steps", 20);
  const sdCfgScaleStore = persistentStore<number>("playground-sdapi-cfg-scale", 7);
  const sdSeedStore = persistentStore<number>("playground-sdapi-seed", -1);
  const sdSamplerStore = persistentStore<string>("playground-sdapi-sampler", "");
  const sdSchedulerStore = persistentStore<string>("playground-sdapi-scheduler", "");
  const sdBatchSizeStore = persistentStore<number>("playground-sdapi-batch-size", 1);

  let prompt = $state("");
  let isGenerating = $derived($busyStore);
  let generatedImages = $state<string[]>([]);
  let showFullscreen = $state(false);
  let fullscreenIndex = $state(0);
  let showSettings = $state(false);

  // SDAPI lora state
  let availableLoras = $state<SdApiLora[]>([]);
  let selectedLoras = $state<SdApiLoraRef[]>([]);
  let isLoadingLoras = $state(false);
  let lorasLoaded = $state(false);
  let loraError = $state<string | null>(null);

  let isSdapi = $derived($apiModeStore === "sdapi");

  async function loadLoras() {
    if (!$selectedModelStore || isLoadingLoras) return;
    isLoadingLoras = true;
    loraError = null;
    try {
      const loras = await fetchSdLoras($selectedModelStore);
      availableLoras = loras;
      lorasLoaded = true;
    } catch (err) {
      availableLoras = [];
      loraError = err instanceof Error ? err.message : t("imageinterface.failed_to_load_loras");
      lorasLoaded = false;
    } finally {
      isLoadingLoras = false;
    }
  }

  function removeLora(path: string) {
    selectedLoras = selectedLoras.filter((l) => l.path !== path);
  }

  function updateLoraMultiplier(path: string, multiplier: number) {
    selectedLoras = selectedLoras.map((l) =>
      l.path === path ? { ...l, multiplier } : l
    );
  }

  function getLoraName(path: string): string {
    return availableLoras.find((l) => l.path === path)?.name ?? path;
  }

  async function generate() {
    const trimmedPrompt = prompt.trim();
    if (!trimmedPrompt || !$selectedModelStore || isGenerating) return;

    await iface.run(async (signal) => {
      if (isSdapi) {
        const [w, h] = $selectedSizeStore.split("x").map(Number);
        const request = {
          model: $selectedModelStore,
          prompt: trimmedPrompt,
          negative_prompt: $sdNegativePromptStore || undefined,
          width: w,
          height: h,
          steps: $sdStepsStore,
          cfg_scale: $sdCfgScaleStore,
          seed: $sdSeedStore,
          batch_size: $sdBatchSizeStore,
          sampler_name: $sdSamplerStore || undefined,
          scheduler: $sdSchedulerStore || undefined,
          lora: selectedLoras.length > 0 ? selectedLoras : undefined,
        };

        const response = await generateSdImage(request, signal);
        if (response.images && response.images.length > 0) {
          generatedImages = response.images.map(
            (img) => `data:image/png;base64,${img}`
          );
        }
      } else {
        const response = await generateImage(
          $selectedModelStore,
          trimmedPrompt,
          $selectedSizeStore,
          signal
        );

        if (response.data && response.data.length > 0) {
          const imageData = response.data[0];
          if (imageData.b64_json) {
            generatedImages = [`data:image/png;base64,${imageData.b64_json}`];
          } else if (imageData.url) {
            generatedImages = [imageData.url];
          }
        }
      }
    });
  }

  function cancelGeneration() {
    iface.cancel();
  }

  function clearImage() {
    generatedImages = [];
    $error = null;
    prompt = "";
  }

  function downloadImage(index: number = 0) {
    const img = generatedImages[index];
    if (!img) return;

    const link = document.createElement("a");
    link.href = img;
    link.download = `generated-image-${Date.now()}-${index}.png`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
  }

  function openFullscreen(index: number = 0) {
    fullscreenIndex = index;
    showFullscreen = true;
  }

  function closeFullscreen(event?: MouseEvent) {
    if (event && event.target !== event.currentTarget) {
      return;
    }
    showFullscreen = false;
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (isSubmitEnter(event)) {
      event.preventDefault();
      generate();
    }
  }
</script>

<div class="flex h-full min-h-0 min-w-0 flex-col overflow-y-auto">
  <!-- Model selector and mode toggle -->
  <div class="shrink-0 flex flex-wrap gap-2 mb-4">
    <ModelSelector
      bind:value={$selectedModelStore}
      placeholder={t("imageinterface.select_an_image_model")}
      disabled={isGenerating}
      match={{ outputModalities: ["image"] }}
    />

    <Select.Root
      type="single"
      value={$apiModeStore}
      onValueChange={(v) => v && apiModeStore.set(v as ImageApiMode)}
    >
      <Select.Trigger class="h-9 w-32">{$apiModeStore}</Select.Trigger>
      <Select.Content>
        <Select.Item value="openai">{t("imageinterface.openai")}</Select.Item>
        <Select.Item value="sdapi">{t("imageinterface.sdapi")}</Select.Item>
      </Select.Content>
    </Select.Root>

    <Select.Root
      type="single"
      value={$selectedSizeStore}
      onValueChange={(v) => v && selectedSizeStore.set(v)}
    >
      <Select.Trigger class="h-9 w-40">{$selectedSizeStore}</Select.Trigger>
      <Select.Content>
        <Select.Group>
          <Select.Label>{t("imageinterface.square")}</Select.Label>
          <Select.Item value="512x512">512x512</Select.Item>
          <Select.Item value="1024x1024">1024x1024</Select.Item>
        </Select.Group>
        <Select.Separator />
        <Select.Group>
          <Select.Label>{t("imageinterface.landscape")}</Select.Label>
          <Select.Item value="1024x768">1024x768 (4:3)</Select.Item>
          <Select.Item value="1280x720">1280x720 (16:9)</Select.Item>
          <Select.Item value="1792x1024">{t("imageinterface.label_1792x1024_sdxl")}</Select.Item>
        </Select.Group>
        <Select.Separator />
        <Select.Group>
          <Select.Label>{t("imageinterface.portrait")}</Select.Label>
          <Select.Item value="768x1024">768x1024 (3:4)</Select.Item>
          <Select.Item value="720x1280">720x1280 (9:16)</Select.Item>
          <Select.Item value="1024x1792">{t("imageinterface.label_1024x1792_sdxl")}</Select.Item>
        </Select.Group>
      </Select.Content>
    </Select.Root>

    {#if isSdapi}
      <Button variant="outline" onclick={() => showSettings = true}>
        {t("imageinterface.settings")}
      </Button>
    {/if}
  </div>

  <!-- Keep settings from consuming the image preview's height. -->
  {#if isSdapi}
    <Dialog.Root bind:open={showSettings}>
    <Dialog.Content class="max-h-[85dvh] overflow-y-auto sm:max-w-2xl">
      <Dialog.Header>
        <Dialog.Title>{t("imageinterface.image_settings")}</Dialog.Title>
        <Dialog.Description>{t("imageinterface.configure_sdapi_generation_parameters_and_loras")}</Dialog.Description>
      </Dialog.Header>
      <div class="grid grid-cols-2 md:grid-cols-4 gap-3 mb-3">
        <label class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{t("imageinterface.steps")}</span>
          <Input
            type="number"
            class="h-8"
            bind:value={$sdStepsStore}
            min="1"
            max="150"
          />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{t("imageinterface.cfg_scale")}</span>
          <Input
            type="number"
            class="h-8"
            bind:value={$sdCfgScaleStore}
            min="1"
            max="30"
            step="0.5"
          />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{t("imageinterface.seed_1_random")}</span>
          <Input
            type="number"
            class="h-8"
            bind:value={$sdSeedStore}
            min="-1"
          />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{t("imageinterface.batch_size")}</span>
          <Input
            type="number"
            class="h-8"
            bind:value={$sdBatchSizeStore}
            min="1"
            max="8"
          />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{t("imageinterface.sampler")}</span>
          <Select.Root
            type="single"
            value={$sdSamplerStore}
            onValueChange={(v) => sdSamplerStore.set(v ?? "")}
          >
            <Select.Trigger class="h-8">{$sdSamplerStore || t("imageinterface.default")}</Select.Trigger>
            <Select.Content>
              <Select.Item value="">{t("imageinterface.default")}</Select.Item>
              <Select.Item value="euler_a">{t("imageinterface.euler_a")}</Select.Item>
              <Select.Item value="euler">{t("imageinterface.euler")}</Select.Item>
              <Select.Item value="heun">{t("imageinterface.heun")}</Select.Item>
              <Select.Item value="dpm2">{t("imageinterface.dpm2")}</Select.Item>
              <Select.Item value="dpmpp2s_a">{t("imageinterface.dpmpp2s_a")}</Select.Item>
              <Select.Item value="dpmpp2m">{t("imageinterface.dpmpp2m")}</Select.Item>
              <Select.Item value="dpmpp2mv2">{t("imageinterface.dpmpp2mv2")}</Select.Item>
              <Select.Item value="ipndm">{t("imageinterface.ipndm")}</Select.Item>
              <Select.Item value="ipndm_v">{t("imageinterface.ipndm_v")}</Select.Item>
              <Select.Item value="lcm">{t("imageinterface.lcm")}</Select.Item>
              <Select.Item value="ddim_trailing">{t("imageinterface.ddim_trailing")}</Select.Item>
              <Select.Item value="tcd">{t("imageinterface.tcd")}</Select.Item>
            </Select.Content>
          </Select.Root>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-xs text-muted-foreground">{t("imageinterface.scheduler")}</span>
          <Select.Root
            type="single"
            value={$sdSchedulerStore}
            onValueChange={(v) => sdSchedulerStore.set(v ?? "")}
          >
            <Select.Trigger class="h-8">{$sdSchedulerStore || t("imageinterface.auto_for_model")}</Select.Trigger>
            <Select.Content>
              <Select.Item value="">{t("imageinterface.auto_for_model")}</Select.Item>
              <Select.Item value="discrete">{t("imageinterface.discrete")}</Select.Item>
              <Select.Item value="karras">{t("imageinterface.karras")}</Select.Item>
              <Select.Item value="exponential">{t("imageinterface.exponential")}</Select.Item>
              <Select.Item value="ays">{t("imageinterface.ays")}</Select.Item>
              <Select.Item value="gits">{t("imageinterface.gits")}</Select.Item>
            </Select.Content>
          </Select.Root>
        </label>
      </div>

      <label class="flex flex-col gap-1 mb-3">
        <span class="text-xs text-muted-foreground">{t("imageinterface.negative_prompt")}</span>
        <Textarea
          bind:value={$sdNegativePromptStore}
          class="max-h-32 resize-none overflow-y-auto"
          rows={2}
          placeholder={t("imageinterface.elements_to_avoid")}
        ></Textarea>
      </label>

      <!-- LoRA Selection -->
      <div>
        <span class="text-xs text-muted-foreground block mb-1">{t("imageinterface.loras")}</span>
        <div class="flex items-center gap-2 mb-2">
          <Button
            variant="outline"
            size="sm"
            onclick={loadLoras}
            disabled={!$selectedModelStore || isLoadingLoras}
          >
            {isLoadingLoras ? "Loading..." : lorasLoaded ? "Reload LoRAs" : "Load LoRAs"}
          </Button>
          {#if lorasLoaded && availableLoras.length > 0}
            <Select.Root
              type="single"
              value=""
              onValueChange={(v) => {
                if (v) {
                  const lora = availableLoras.find((l) => l.path === v);
                  if (lora && !selectedLoras.some((s) => s.path === v)) {
                    selectedLoras = [...selectedLoras, { path: lora.path, multiplier: 1.0 }];
                  }
                }
              }}
            >
              <Select.Trigger class="h-8 flex-1">{t("imageinterface.add_a_lora")}</Select.Trigger>
              <Select.Content>
                {#each availableLoras.filter((l) => !selectedLoras.some((s) => s.path === l.path)) as lora (lora.path)}
                  <Select.Item value={lora.path}>{lora.name}</Select.Item>
                {/each}
              </Select.Content>
            </Select.Root>
          {/if}
        </div>
        {#if loraError}
          <p class="text-xs text-red-500 mb-1">{loraError}</p>
        {/if}
        {#if lorasLoaded && availableLoras.length === 0}
          <p class="text-xs text-muted-foreground">{t("imageinterface.no_loras_available")}</p>
        {/if}
        {#if selectedLoras.length > 0}
          <div class="flex flex-col gap-1.5">
            {#each selectedLoras as lora}
              <div class="flex items-center gap-2 text-sm">
                <span class="flex-1 truncate">{getLoraName(lora.path)}</span>
                <Input
                  type="number"
                  class="h-7 w-20 text-xs"
                  value={lora.multiplier}
                  oninput={(e) => updateLoraMultiplier(lora.path, parseFloat((e.target as HTMLInputElement).value) || 1)}
                  min="0"
                  max="2"
                  step="0.1"
                />
                <Button
                  variant="outline"
                  size="sm"
                  class="h-7 px-1.5 text-xs hover:bg-destructive hover:text-destructive-foreground"
                  onclick={() => removeLora(lora.path)}
                  aria-label={t("imageinterface.remove_lora")}
                >
                  <X class="size-3" />
                </Button>
              </div>
            {/each}
          </div>
        {/if}
      </div>
      <Dialog.Footer>
        <Button onclick={() => showSettings = false}>{t("imageinterface.done")}</Button>
      </Dialog.Footer>
    </Dialog.Content>
    </Dialog.Root>
  {/if}

  <!-- Empty state for no models configured -->
  {#if !$hasListedModels}
    <EmptyState message={t("imageinterface.no_models")} />
  {:else}
    <!-- Image display area -->
    <div class="min-h-48 min-w-0 flex-1 overflow-hidden mb-4 flex items-center justify-center bg-background border border-border rounded-md" role="region" aria-label={t("imageinterface.generated_images")}>
      {#if isGenerating}
        <div class="text-center text-muted-foreground">
          <div class="inline-block w-8 h-8 border-4 border-primary border-t-transparent rounded-full animate-spin mb-2"></div>
          <p>{t("imageinterface.generating_image")}</p>
        </div>
      {:else if $error}
        <!-- Keyboard users need to focus this region to scroll long API errors. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div
          class="h-full w-full overflow-auto text-center text-red-500 p-4 [overflow-wrap:anywhere]"
          role="region"
          aria-label={t("imageinterface.image_generation_error")}
          tabindex="0"
        >
          <p class="font-medium">{t("imageinterface.error")}</p>
          <p class="text-sm mt-1">{$error}</p>
        </div>
      {:else if generatedImages.length > 1}
        <div class="grid grid-cols-2 auto-rows-[minmax(10rem,1fr)] gap-2 p-2 w-full h-full min-h-0 overflow-auto">
          {#each generatedImages as img, i}
            <div class="relative flex min-h-0 min-w-0 items-center justify-center">
              <button
                class="h-full w-full min-h-0 min-w-0 p-0 border-0 bg-transparent cursor-pointer"
                onclick={() => openFullscreen(i)}
                aria-label={t("imageinterface.view_fullscreen")}
              >
                <img
                  src={img}
                  alt={t("imageinterface.ai_content_number", { count: i + 1 })}
                  class="h-full w-full object-scale-down hover:opacity-90 transition-opacity"
                />
              </button>
              <Button
                variant="secondary"
                size="icon"
                class="absolute bottom-2 right-2 h-8 w-8 bg-black/60 hover:bg-black/80 text-white"
                onclick={(e) => { e.stopPropagation(); downloadImage(i); }}
                aria-label={t("imageinterface.download_image")}
              >
                <Download class="size-4" />
              </Button>
            </div>
          {/each}
        </div>
      {:else if generatedImages.length === 1}
        <div class="relative h-full w-full min-h-0 min-w-0 flex items-center justify-center p-2">
          <button
            class="h-full w-full min-h-0 min-w-0 p-0 border-0 bg-transparent cursor-pointer"
            onclick={() => openFullscreen(0)}
            aria-label={t("imageinterface.view_fullscreen")}
          >
            <img
              src={generatedImages[0]}
              alt={t("imageinterface.ai_generated_content")}
              class="h-full w-full object-scale-down hover:opacity-90 transition-opacity"
            />
          </button>
          <Button
            variant="secondary"
            size="icon"
            class="absolute bottom-2 right-2 bg-black/60 hover:bg-black/80 text-white"
            onclick={(e) => { e.stopPropagation(); downloadImage(0); }}
            aria-label={t("imageinterface.download_image")}
          >
            <Download class="size-5" />
          </Button>
        </div>
      {:else}
        <div class="text-center text-muted-foreground">
          <p>{t("imageinterface.enter_a_prompt_below_to_generate_an_image")}</p>
        </div>
      {/if}
    </div>

    <!-- Prompt input area -->
    <div class="shrink-0 flex flex-col md:flex-row gap-2">
      <ExpandableTextarea
        bind:value={prompt}
        class="max-h-32 overflow-y-auto md:max-h-40"
        placeholder={t("imageinterface.describe_the_image_you_want_to_generate")}
        rows={3}
        onkeydown={handleKeyDown}
        disabled={isGenerating || !$selectedModelStore}
      />
      <div class="flex flex-row md:flex-col gap-2">
        {#if isGenerating}
          <Button variant="destructive" class="flex-1 md:flex-none" onclick={cancelGeneration}>
            {t("imageinterface.cancel")}
          </Button>
        {:else}
          <Button
            class="flex-1 md:flex-none"
            onclick={generate}
            disabled={!prompt.trim() || !$selectedModelStore}
          >
            {t("imageinterface.generate")}
          </Button>
          <Button
            variant="outline"
            class="flex-1 md:flex-none"
            onclick={clearImage}
            disabled={generatedImages.length === 0 && !$error && !prompt.trim()}
          >
            {t("imageinterface.clear")}
          </Button>
        {/if}
      </div>
    </div>
  {/if}
</div>

<!-- Fullscreen dialog -->
{#if showFullscreen && generatedImages[fullscreenIndex]}
  <div
    class="fixed inset-0 bg-black/90 z-50 flex items-center justify-center p-4"
    onclick={(e) => closeFullscreen(e)}
    onkeydown={(e) => e.key === 'Escape' && closeFullscreen()}
    role="dialog"
    aria-modal="true"
    tabindex="-1"
  >
    <Button
      variant="secondary"
      size="icon"
      class="absolute top-4 right-4 bg-black/60 hover:bg-black/80 text-white"
      onclick={() => closeFullscreen()}
      aria-label={t("imageinterface.close_fullscreen")}
    >
      <X class="size-6" />
    </Button>
    <img
      src={generatedImages[fullscreenIndex]}
      alt={t("imageinterface.ai_generated_content")}
      class="max-w-full max-h-full object-contain pointer-events-none"
    />
  </div>
{/if}
