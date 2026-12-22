<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { get } from "svelte/store";
  import { hasListedModels, playgroundModels } from "../../stores/api";
  import { persistentStore } from "../../stores/persistent";
  import { showGenerationStats } from "../../stores/generationStats";
  import { streamChatCompletion, type Endpoint } from "../../lib/chatApi";
  import { currentStats, markCancelled, startTracking, trackChunk } from "../../lib/generationStats";
  import { DOCS_AGENT_SYSTEM_PROMPT } from "../../lib/prompts/docsAgent";
  import { playgroundStores } from "../../stores/playgroundActivity";
  import type { ChatMessage, ContentPart } from "../../lib/types";
  import { isSubmitEnter } from "../../lib/ime";
  import { appendImageFiles, pasteImageFiles } from "../../lib/chatImages";
  import ChatMessageComponent from "./ChatMessage.svelte";
  import ModelSelector from "./ModelSelector.svelte";
  import PlacementOverride from "./PlacementOverride.svelte";
  import ChatComposer from "./ChatComposer.svelte";
  import EmptyState from "../EmptyState.svelte";
  import { Settings, Paperclip, SquarePen } from "@lucide/svelte";
  import HistoryMenu from "./HistoryMenu.svelte";
  import HistorySettings from "./HistorySettings.svelte";
  import { createChatHistory } from "../../stores/chatHistory";
  import { placementRevision, playgroundEffectiveInstance, playgroundGPUOverride, playgroundOverrideReset } from "../../stores/manualPlacement";
  import { useConversation } from "../../lib/hooks/conversation.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Textarea } from "$lib/components/ui/textarea/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Tabs, TabsContent, TabsList, TabsTrigger } from "$lib/components/ui/tabs/index.js";
  import { X } from "@lucide/svelte";

  const selectedModelStore = persistentStore<string>("playground-selected-model", "");
  const systemPromptStore = persistentStore<string>("playground-system-prompt", "");
  const parameterEnabledStore = persistentStore("playground-parameters-enabled", {
    temperature: false,
    topP: false,
    minP: false,
    topK: false,
    maxTokens: false,
  });
  const temperatureStore = persistentStore<number>("playground-temperature", 0.7);
  const endpointStore = persistentStore<Endpoint>("playground-endpoint", "v1/chat/completions");
  const maxTokensStore = persistentStore<number>("playground-max-tokens", 4096);
  const topPStore = persistentStore<number>("playground-top-p", 1);
  const topKStore = persistentStore<number>("playground-top-k", 40);
  const minPStore = persistentStore<number>("playground-min-p", 0);

  // This tab was briefly the docs agent; that is the Docs tab now. Anyone who
  // used it in between has the agent's prompt persisted here, which is not a
  // prompt they chose, so it is cleared once.
  if (get(systemPromptStore) === DOCS_AGENT_SYSTEM_PROMPT) {
    systemPromptStore.set("");
  }

  /** Chat holds no tool turns; the Docs tab is where tool calling lives. */
  type PlainMessage = ChatMessage & { role: "user" | "assistant" | "system" };

  /** What a saved conversation brings back with its messages. */
  interface ChatSettings {
    model: string;
    systemPrompt: string;
    endpoint: Endpoint;
    parameterEnabled?: typeof $parameterEnabledStore;
    temperature: number;
    maxTokens: number;
    topP: number;
    topK: number;
    minP: number;
  }

  // Tool turns are not part of this tab; see PlainMessage. They are dropped
  // when a conversation loads, since sending one upstream is a hard 400.
  const history = createChatHistory<ChatSettings>({
    namespace: "chat",
    legacyKeys: ["playground-messages"],
    defaultLimit: 1,
    sanitize: (msgs) => msgs.filter((msg) => msg.role !== "tool" && !msg.tool_calls?.length),
  });

  let messages = $state<PlainMessage[]>([]);
  let userInput = $state("");
  let isStreaming = $state(false);
  let isReasoning = $state(false);
  let reasoningStartTime = $state<number>(0);
  let abortController = $state<AbortController | null>(null);
  let messagesContainer: HTMLDivElement | undefined = $state();
  let inputRef: HTMLTextAreaElement | null = $state(null);
  let showSettings = $state(false);
  let attachedImages = $state<string[]>([]);
  let fileInput = $state<HTMLInputElement | null>(null);
  let imageError = $state<string | null>(null);

  function recordPlacementResponse(response: Response) {
    playgroundEffectiveInstance.set(response.headers.get("X-Llama-Swap-Instance"));
    placementRevision.update((revision) => revision + 1);
  }

  let userScrolledUp = $state(false);

  /**
   * Context window of the model the next request goes to. Looked up when the
   * turn starts and stored with its stats, so a later switch of the dropdown
   * does not rewrite older turns. The selector also offers aliases, which are
   * not model entries themselves, so those resolve through their model.
   */
  function selectedContextLength(): number | undefined {
    const id = $selectedModelStore;
    return $playgroundModels.find((m) => m.id === id || m.aliases?.includes(id))?.context_length;
  }

  $effect(() => {
    playgroundStores.chatStreaming.set(isStreaming);
  });

  let wasStreaming = $state(false);
  $effect(() => {
    if (wasStreaming && !isStreaming) {
      inputRef?.focus();
    }
    wasStreaming = isStreaming;
  });

  // The settings dialog follows the visual viewport (see TextEditDialog):
  // mobile browsers keep the layout viewport full size when the keyboard
  // opens, so without this the keys cover the bottom of the dialog. While
  // open, the dialog tracks the visible area and is anchored to its top.
  let visibleViewport = $state<{ top: number; height: number } | null>(null);
  $effect(() => {
    if (!showSettings) return;
    const vv = window.visualViewport;
    if (!vv) return;
    const update = () => {
      visibleViewport = { top: vv.offsetTop, height: vv.height };
    };
    update();
    vv.addEventListener("resize", update);
    vv.addEventListener("scroll", update);
    return () => {
      vv.removeEventListener("resize", update);
      vv.removeEventListener("scroll", update);
    };
  });

  const settingsStyle = $derived(
    visibleViewport
      ? `top: ${visibleViewport.top + 16}px; max-height: ${visibleViewport.height - 32}px`
      : ""
  );

  // The prompt is bound straight to the store, so "save" is the dialog
  // closing (Done, X, overlay, Escape). That is when surrounding whitespace
  // is trimmed, whichever way it closes.
  $effect(() => {
    if (showSettings) return;
    const trimmed = $systemPromptStore.trim();
    if (trimmed !== $systemPromptStore) systemPromptStore.set(trimmed);
  });

  function handleMessagesScroll() {
    if (!messagesContainer) return;
    const { scrollTop, scrollHeight, clientHeight } = messagesContainer;
    // Consider "at bottom" if within 40px of the bottom
    userScrolledUp = scrollHeight - scrollTop - clientHeight > 40;
  }

  // Auto-scroll when messages change — skip if user scrolled up
  $effect(() => {
    if (messages.length > 0 && messagesContainer && !userScrolledUp) {
      messagesContainer.scrollTo({
        top: messagesContainer.scrollHeight,
        behavior: isStreaming ? "instant" : "smooth",
      });
    }
  });

  let historyNotice = $state<string | null>(null);

  function currentSettings(): ChatSettings {
    return {
      model: $selectedModelStore,
      systemPrompt: $systemPromptStore,
      endpoint: $endpointStore,
      parameterEnabled: { ...$parameterEnabledStore },
      temperature: $temperatureStore,
      maxTokens: $maxTokensStore,
      topP: $topPStore,
      topK: $topKStore,
      minP: $minPStore,
    };
  }

  function applySettings(settings: ChatSettings) {
    historyNotice = null;
    const known = get(playgroundModels);
    const gone =
      Boolean(settings.model) &&
      known.length > 0 &&
      !known.some((m) => m.id === settings.model || m.aliases?.includes(settings.model));
    if (gone) {
      historyNotice = t("chatinterface.model_unavailable", { model: settings.model });
    } else {
      selectedModelStore.set(settings.model);
    }
    systemPromptStore.set(settings.systemPrompt);
    endpointStore.set(settings.endpoint);
    if (settings.parameterEnabled) parameterEnabledStore.set(settings.parameterEnabled);
    temperatureStore.set(settings.temperature);
    maxTokensStore.set(settings.maxTokens);
    topPStore.set(settings.topP);
    topKStore.set(settings.topK);
    minPStore.set(settings.minP);
  }

  const conversation = useConversation<ChatSettings>({
    history,
    getMessages: () => messages,
    setMessages: (next) => (messages = next as PlainMessage[]),
    getSettings: currentSettings,
    applySettings,
    isStreaming: () => isStreaming,
  });

  function selectHistory(id: string) {
    void conversation.open(id).then((ok) => {
      if (ok) {
        isReasoning = false;
        reasoningStartTime = 0;
        userScrolledUp = false;
      }
    });
  }

  async function sendMessage() {
    const trimmedInput = userInput.trim();
    if ((!trimmedInput && attachedImages.length === 0) || !$selectedModelStore || isStreaming || conversation.loading) return;

    userScrolledUp = false;

    // Build message content (multimodal if images attached)
    let content: string | ContentPart[];
    if (attachedImages.length > 0) {
      const parts: ContentPart[] = [];
      if (trimmedInput) {
        parts.push({ type: "text", text: trimmedInput });
      }
      for (const url of attachedImages) {
        parts.push({ type: "image_url", image_url: { url } });
      }
      content = parts;
    } else {
      content = trimmedInput;
    }

    // Add user message
    messages = [...messages, { role: "user", content }];
    userInput = "";
    attachedImages = [];
    imageError = null;

    // Generate response from the new user message
    await regenerateFromIndex(messages.length - 1);
  }

  function cancelStreaming() {
    abortController?.abort();
  }

  function newChat() {
    if (isStreaming) {
      cancelStreaming();
    }
    historyNotice = null;
    void conversation.newChat();
    isReasoning = false;
    reasoningStartTime = 0;
  }

  /** Merges a patch into the last message. */
  function patchLast(patch: Partial<PlainMessage>) {
    messages = messages.map((msg, i) => (i === messages.length - 1 ? { ...msg, ...patch } : msg));
  }

  function lastText(): string {
    const last = messages[messages.length - 1];
    return typeof last?.content === "string" ? last.content : "";
  }

  /** Applies a streamed delta to the in-progress assistant message. */
  function appendDelta(kind: "content" | "reasoning", text: string) {
    if (kind === "reasoning") {
      if (!isReasoning) {
        isReasoning = true;
        reasoningStartTime = Date.now();
      }
      const last = messages[messages.length - 1];
      patchLast({ reasoning_content: (last?.reasoning_content || "") + text });
      return;
    }

    // The first content delta ends the reasoning phase.
    if (isReasoning) {
      patchLast({ reasoningTimeMs: Date.now() - reasoningStartTime });
      isReasoning = false;
    }
    patchLast({ content: lastText() + text });
  }

  function handleTurnError(error: unknown) {
    if (error instanceof Error && error.name === "AbortError") {
      // Cancelled by the user: keep the partial response.
      if (isReasoning && reasoningStartTime > 0) {
        patchLast({ reasoningTimeMs: Date.now() - reasoningStartTime });
      }
      patchLast({ interrupted: "cancelled" });
      return;
    }
    const message = error instanceof Error ? error.message : t("chatinterface.an_error_occurred");
    patchLast({ content: lastText() + `\n\n**Error:** ${message}`, interrupted: "error" });
  }

  /** The conversation to send, with the optional system prompt prepended. */
  function requestMessages(): ChatMessage[] {
    const out: ChatMessage[] = [];
    if ($systemPromptStore.trim()) {
      out.push({ role: "system", content: $systemPromptStore.trim() });
    }
    out.push(...messages.slice(0, -1)); // everything but the empty placeholder
    return out;
  }

  /**
   * The stats a message is shown with. An assistant turn carries its own; a
   * user message borrows the turn it prompted, so its prompt-processing line
   * sits right under it. Nothing when stats are switched off in settings;
   * they are still tracked, so switching them back on shows past turns too.
   */
  function statsFor(idx: number) {
    if (!$showGenerationStats) return undefined;
    const msg = messages[idx];
    if (msg.role === "assistant") return msg.stats;
    const next = messages[idx + 1];
    return next?.role === "assistant" ? next.stats : undefined;
  }

  /** True for the streaming assistant turn and the user message that prompted it. */
  function statsLiveFor(idx: number) {
    return $showGenerationStats && isStreaming && idx >= messages.length - 2;
  }

  async function regenerateFromIndex(idx: number) {
    // Remove all messages after the edited user message
    messages = messages.slice(0, idx + 1);

    // Add empty assistant message for the new response
    messages = [...messages, { role: "assistant", content: "" }];

    isStreaming = true;
    playgroundEffectiveInstance.set(null);
    isReasoning = false;
    reasoningStartTime = 0;
    abortController = new AbortController();
    const gpuOverride = get(playgroundGPUOverride);
    playgroundGPUOverride.set("");
    playgroundOverrideReset.update((value) => value + 1);

    // Stats are refreshed on every chunk and, so the clocks keep moving while
    // the backend is quiet (prompt processing, a slow token), on a timer too.
    const tracker = startTracking(performance.now(), selectedContextLength());
    const ticker = window.setInterval(() => {
      patchLast({ stats: currentStats(tracker, performance.now(), true) });
    }, 200);

    try {
      const stream = streamChatCompletion(
        $selectedModelStore,
        requestMessages(),
        abortController.signal,
        {
          gpuOverride,
          onResponse: recordPlacementResponse,
          endpoint: $endpointStore,
          temperature: $parameterEnabledStore.temperature ? $temperatureStore : undefined,
          top_p: $parameterEnabledStore.topP ? $topPStore : undefined,
          top_k: $parameterEnabledStore.topK ? $topKStore : undefined,
          min_p: $parameterEnabledStore.minP ? $minPStore : undefined,
          max_tokens: $parameterEnabledStore.maxTokens ? $maxTokensStore : undefined,
        }
      );

      for await (const chunk of stream) {
        const now = performance.now();
        trackChunk(tracker, chunk, now);
        if (chunk.done) break;
        if (chunk.reasoning_content) appendDelta("reasoning", chunk.reasoning_content);
        if (chunk.content) appendDelta("content", chunk.content);
        patchLast({ stats: currentStats(tracker, now, true) });
      }
    } catch (error) {
      if (error instanceof Error && error.name === "AbortError") markCancelled(tracker);
      handleTurnError(error);
    } finally {
      window.clearInterval(ticker);
      patchLast({ stats: currentStats(tracker, performance.now(), false) });
      isStreaming = false;
      isReasoning = false;
      abortController = null;
    }
  }

  async function editMessage(idx: number, newContent: string) {
    if (isStreaming || conversation.loading || !$selectedModelStore) return;

    // Update the user message at the specified index
    messages = messages.map((msg, i) =>
      i === idx ? { ...msg, content: newContent } : msg
    );

    // Trigger a new chat request with the updated messages
    await regenerateFromIndex(idx);
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (isSubmitEnter(event)) {
      event.preventDefault();
      sendMessage();
    }
  }

  async function processImageFiles(files: File[]): Promise<void> {
    imageError = null;
    const error = await appendImageFiles(files, () => attachedImages, (images) => {
      attachedImages = images;
    });
    if (error) imageError = error;
  }

  function handleImageSelect(event: Event) {
    const input = event.target as HTMLInputElement;
    if (input.files && input.files.length > 0) {
      processImageFiles(Array.from(input.files));
    }
    // Reset the input so the same file can be selected again
    input.value = "";
  }

  function handleImagePaste(event: ClipboardEvent) {
    pasteImageFiles(event, processImageFiles);
  }

  function removeImage(idx: number) {
    attachedImages = attachedImages.filter((_, i) => i !== idx);
    imageError = null;
  }
</script>

<div class="flex flex-col h-full">
  <!-- Model selector and controls -->
  <div class="mb-3 flex shrink-0 gap-2">
    <HistoryMenu {history} disabled={isStreaming} onSelect={selectHistory} onCleared={conversation.detach} />
    <ModelSelector
      bind:value={$selectedModelStore}
      placeholder={t("chatinterface.select_a_model")}
      disabled={isStreaming}
      match={{
        inputModalities: ["text", "image"],
        outputModalities: ["text"],
        // Pooling fine-tunes that chat incoherently; still listed under Local.
        excludeCapabilities: ["embeddings", "reranker"],
      }}
    />
    <PlacementOverride model={$selectedModelStore} disabled={isStreaming || conversation.loading} />
    <div class="flex shrink-0 gap-2">
      <Button variant="outline" size="icon" onclick={() => (showSettings = true)} title={t("chatinterface.chat_settings")}>
        <Settings />
      </Button>
      <Button variant="outline" onclick={newChat} disabled={messages.length === 0 && !isStreaming} title={t("chatinterface.new_chat")}>
        <SquarePen />
        <span class="hidden sm:inline">{t("chatinterface.new_chat_2")}</span>
      </Button>
    </div>
  </div>

  {#if historyNotice}
    <p class="text-muted-foreground mb-2 shrink-0 px-1 text-xs">{historyNotice}</p>
  {/if}

  <!-- Settings dialog -->
  <Dialog.Root bind:open={showSettings}>
    <Dialog.Content
      class="top-8 translate-y-0 max-w-xl max-h-[calc(100dvh-2rem)] overflow-y-auto"
      style={settingsStyle}
    >
      <Dialog.Header>
        <Dialog.Title>{t("chatinterface.chat_settings_2")}</Dialog.Title>
      </Dialog.Header>

      <!-- Stacking every setting in one scroll left the system prompt textarea
         huge on a phone with no way to shrink the window, so the sections are
         tabs now and only one shows at a time. -->
      <Tabs value="prompt" class="flex flex-col gap-2">
        <TabsList variant="line" class="justify-start">
          <TabsTrigger value="prompt">{t("chatinterface.prompt")}</TabsTrigger>
          <TabsTrigger value="params">{t("chatinterface.parameters")}</TabsTrigger>
          <TabsTrigger value="history">{t("chatinterface.history")}</TabsTrigger>
        </TabsList>

        <TabsContent value="prompt">
          <Label class="sr-only" for="system-prompt">{t("chatinterface.system_prompt")}</Label>
          <Textarea
            id="system-prompt"
            class="resize-y min-h-24 max-h-[50dvh]"
            placeholder={t("chatinterface.you_are_a_helpful_assistant")}
            rows={5}
            bind:value={$systemPromptStore}
            disabled={isStreaming}
          />
        </TabsContent>

        <TabsContent value="params" class="space-y-4">
          <div>
            <Label class="mb-1" for="endpoint">{t("chatinterface.endpoint")}</Label>
            <Select.Root
              type="single"
              value={$endpointStore}
              onValueChange={(v) => v && endpointStore.set(v as Endpoint)}
            >
              <Select.Trigger class="w-full">/{$endpointStore}</Select.Trigger>
              <Select.Content>
                <Select.Item value="v1/chat/completions">{t("chatinterface.v1_chat_completions")}</Select.Item>
                <Select.Item value="v1/messages">{t("chatinterface.v1_messages")}</Select.Item>
                <Select.Item value="v1/responses">{t("chatinterface.v1_responses")}</Select.Item>
              </Select.Content>
            </Select.Root>
          </div>
          <div>
            <div class="mb-1 flex items-center justify-between gap-2">
              <Label for="temperature">
                {t("chatinterface.temperature")} {$temperatureStore.toFixed(2)}
              </Label>
              <input
                type="checkbox"
                class="accent-primary"
                aria-label={t("chatinterface.enable_temperature")}
                bind:checked={$parameterEnabledStore.temperature}
                disabled={isStreaming}
              />
            </div>
            <input
              id="temperature"
              type="range"
              min="0"
              max="2"
              step="0.05"
              class="accent-primary w-full"
              bind:value={$temperatureStore}
              disabled={isStreaming || !$parameterEnabledStore.temperature}
            />
            <div class="text-muted-foreground mt-1 flex justify-between text-xs">
              <span>{t("chatinterface.precise_0")}</span>
              <span>{t("chatinterface.creative_2")}</span>
            </div>
          </div>
          <div>
            <div class="mb-1 flex items-center justify-between gap-2">
              <Label for="top-p">
                {t("chatinterface.top_p_nucleus")} {$topPStore.toFixed(2)}
              </Label>
              <input
                type="checkbox"
                class="accent-primary"
                aria-label={t("chatinterface.enable_top_p")}
                bind:checked={$parameterEnabledStore.topP}
                disabled={isStreaming}
              />
            </div>
            <input
              id="top-p"
              type="range"
              min="0.01"
              max="1"
              step="0.01"
              class="accent-primary w-full"
              bind:value={$topPStore}
              disabled={isStreaming || !$parameterEnabledStore.topP}
            />
            <div class="text-muted-foreground mt-1 flex justify-between text-xs">
              <span>{t("chatinterface.narrow_0_01")}</span>
              <span>{t("chatinterface.off_1")}</span>
            </div>
          </div>
          <div>
            <div class="mb-1 flex items-center justify-between gap-2">
              <Label for="min-p">
                {t("chatinterface.min_p")} {$minPStore.toFixed(2)}
              </Label>
              <input
                type="checkbox"
                class="accent-primary"
                aria-label={t("chatinterface.enable_min_p")}
                bind:checked={$parameterEnabledStore.minP}
                disabled={isStreaming}
              />
            </div>
            <input
              id="min-p"
              type="range"
              min="0"
              max="1"
              step="0.01"
              class="accent-primary w-full"
              bind:value={$minPStore}
              disabled={isStreaming || !$parameterEnabledStore.minP}
            />
            <p class="text-muted-foreground mt-1 text-xs">{t("chatinterface.off_at_0_only_sent_on_v1_chat_completions")}</p>
          </div>
          <div>
            <div class="mb-1 flex items-center justify-between gap-2">
              <Label for="top-k">{t("chatinterface.top_k")}</Label>
              <input
                type="checkbox"
                class="accent-primary"
                aria-label={t("chatinterface.enable_top_k")}
                bind:checked={$parameterEnabledStore.topK}
                disabled={isStreaming}
              />
            </div>
            <Input
              id="top-k"
              type="number"
              min="0"
              max="10000"
              step="1"
              bind:value={$topKStore}
              disabled={isStreaming || !$parameterEnabledStore.topK}
            />
            <p class="text-muted-foreground mt-1 text-xs">{t("chatinterface.label_0_disables_it_not_sent_on_v1_responses")}</p>
          </div>
          <div>
            <div class="mb-1 flex items-center justify-between gap-2">
              <Label for="max-tokens">{t("chatinterface.max_tokens")}</Label>
              <input
                type="checkbox"
                class="accent-primary"
                aria-label={t("chatinterface.enable_max_tokens")}
                bind:checked={$parameterEnabledStore.maxTokens}
                disabled={isStreaming}
              />
            </div>
            <Input id="max-tokens" type="number" min="1" bind:value={$maxTokensStore} disabled={isStreaming || !$parameterEnabledStore.maxTokens} />
            <p class="text-muted-foreground mt-1 text-xs">{t("chatinterface.defaults_to_4096_for_v1_messages_when_disabled")}</p>
          </div>
        </TabsContent>

        <TabsContent value="history">
          <HistorySettings {history} disabled={isStreaming} onCleared={conversation.detach} />
        </TabsContent>
      </Tabs>

      <Dialog.Footer>
        <Button variant="outline" onclick={() => (showSettings = false)}>{t("chatinterface.done")}</Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>

  <!-- Empty state for no models configured -->
  {#if !$hasListedModels}
    <EmptyState message={t("chatinterface.no_models_configured_add_models_to_your_configuration_to_start_chatting")} />
  {:else}
    <!-- Messages area. The conversation is one centered column, the same
         width as the composer below it, so lines stay readable on a wide
         desktop and take the full width of a phone. -->
    <div
      class="mb-3 flex-1 overflow-y-auto px-1 sm:px-2"
      bind:this={messagesContainer}
      onscroll={handleMessagesScroll}
    >
      {#if messages.length === 0}
        {#if !conversation.loading}
          <EmptyState full message={t("chatinterface.start_a_conversation_by_typing_a_message_below")} />
        {/if}
      {:else}
        <div class="mx-auto w-full max-w-3xl py-2">
        {#each messages as message, idx (idx)}
          <ChatMessageComponent
            role={message.role}
            content={message.content}
            reasoning_content={message.reasoning_content}
            reasoningTimeMs={message.reasoningTimeMs}
            isStreaming={isStreaming && idx === messages.length - 1 && message.role === "assistant"}
            isReasoning={isReasoning && idx === messages.length - 1 && message.role === "assistant"}
            stats={statsFor(idx)}
            statsLive={statsLiveFor(idx)}
            onEdit={message.role === "user" ? (newContent) => editMessage(idx, newContent) : undefined}
            interrupted={message.interrupted}
            onRegenerate={!isStreaming && !conversation.loading && message.role === "assistant" && idx > 0 && messages[idx - 1].role === "user"
              ? () => regenerateFromIndex(idx - 1)
              : undefined}
          />
        {/each}
        </div>
      {/if}
    </div>

    <!-- Input area -->
    <div class="mx-auto w-full max-w-3xl shrink-0 px-1 sm:px-2">
      <!-- Hidden file input -->
      <input
        type="file"
        accept=".jpg,.jpeg,.png,.gif,.webp"
        multiple
        class="hidden"
        bind:this={fileInput}
        onchange={handleImageSelect}
      />

      <ChatComposer
        bind:ref={inputRef}
        bind:value={userInput}
        placeholder={t("chatinterface.type_a_message")}
        onkeydown={handleKeyDown}
        onpaste={handleImagePaste}
        disabled={isStreaming || conversation.loading || !$selectedModelStore}
        streaming={isStreaming}
        canSend={Boolean(userInput.trim()) || attachedImages.length > 0}
        onsend={sendMessage}
        onstop={cancelStreaming}
      >
        {#snippet attachments()}
          {#if attachedImages.length > 0}
            <div class="flex flex-wrap gap-2 px-3 pt-3">
              {#each attachedImages as imageUrl, idx (idx)}
                <div class="relative">
                  <img
                    src={imageUrl}
                    alt={t("chatinterface.attached_image", { count: idx + 1 })}
                    class="size-16 rounded-lg object-cover"
                  />
                  <Button
                    variant="secondary"
                    size="icon-xs"
                    class="absolute -top-1.5 -right-1.5 rounded-full shadow-sm"
                    onclick={() => removeImage(idx)}
                    title={t("chatinterface.remove_image")}
                  >
                    <X class="size-3" />
                  </Button>
                </div>
              {/each}
            </div>
          {/if}
          {#if imageError}
            <div class="text-destructive px-3 pt-2 text-xs">
              {imageError}
            </div>
          {/if}
        {/snippet}
        {#snippet leading()}
          <Button
            variant="ghost"
            size="icon-lg"
            class="text-muted-foreground shrink-0 rounded-full"
            onclick={() => fileInput?.click()}
            disabled={isStreaming || conversation.loading || !$selectedModelStore}
            title={t("chatinterface.attach_image_or_paste_it_into_the_message_box")}
            aria-label={t("chatinterface.attach_image")}
          >
            <Paperclip />
          </Button>
        {/snippet}
      </ChatComposer>
    </div>
  {/if}
</div>

