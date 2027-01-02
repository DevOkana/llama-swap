import { t } from "$lib/i18n/index.svelte.js";
import { mergeRouting, mergeSettings } from "./managerDraft";
import { ManagerSession } from "./managerSession.svelte";
import { active, ManagerError, type StorageDevice, type StorageItem, type Task } from "./manager";
import { draftFrom, settingsFrom, startupError, validationError, type Draft, type SettingsResponse, type StartupOptions } from "./managerSettings";
import {
  modelsDirty,
  modelsError,
  modelsPayload,
  restoreRoutingPart,
  routerDirty,
  routerError,
  routerPayload,
  routingDraft,
  type RoutingDraft,
  type RoutingResponse,
} from "./managerRouting";

type Part = "models" | "router";
export type ConfigBackup = { id: string; name: string; size: number; modifiedAt: string; latest: boolean };

export class SettingsStore extends ManagerSession {
  response = $state.raw<SettingsResponse>();
  draft = $state<Draft>();
  task = $state<Task>();
  waiting = $derived(!!this.task && active(this.task));
  private saved = $derived(this.response && JSON.stringify(settingsFrom(draftFrom(this.response.settings))));
  dirty = $derived(!!this.draft && JSON.stringify(settingsFrom(this.draft)) !== this.saved);
  invalid = $derived(this.draft ? validationError(this.draft, this.response?.settings.downloadLimitMBps !== undefined) : "");
  startupDraft = $state<StartupOptions>();
  startupDirty = $derived(!!this.startupDraft && JSON.stringify(this.startupDraft) !== JSON.stringify(this.response?.startupOptions));
  startupInvalid = $derived(this.startupDraft ? startupError(this.startupDraft) : "");
  confirming = $state(false);
  routing = $state.raw<RoutingResponse>();
  routingDraft = $state<RoutingDraft>();
  newGroupName = $state("");
  private routingSaved = $derived(this.routing && routingDraft(this.routing));
  dirtyPart = $derived({
    models: !!this.routingDraft && !!this.routingSaved && modelsDirty(this.routingDraft, this.routingSaved),
    router: !!this.routingDraft && !!this.routingSaved && routerDirty(this.routingDraft, this.routingSaved),
  });
  invalidPart = $derived({
    models: this.routingDraft ? modelsError(this.routingDraft) : "",
    router: this.routingDraft ? routerError(this.routingDraft) : "",
  });
  confirmingPart = $state<Part | "">("");
  placementRuntime = $state.raw<RoutingResponse["placementRuntime"]>(null);
  placementRuntimeError = $state("");
  hasGpuError = $derived(!!this.placementRuntimeError || this.placementRuntime?.gpus?.some((gpu) => gpu.unavailableReason));
  backups = $state<ConfigBackup[]>([]);
  backupsLoading = $state(false);
  backupsLoaded = $state(false);
  backupsError = $state("");
  storageDevices = $state<StorageDevice[]>([]);
  storageItems = $state<StorageItem[]>([]);
  storageLoaded = $state(false);
  storageLoading = $state(false);
  storageError = $state("");
  storageTask = $state<Task>();
  storageTaskAction = $state<"scan" | "delete">();
  storageOpen = false;
  backupsConfirming = $state(false);
  section = $state("general");
  private placementRuntimePollTimer?: ReturnType<typeof setInterval>;
  private placementRuntimePolling = false;
  private lastPlacementPoll = -Infinity;
  // Which card shows the error or notice of the last save.
  scope = $state<"settings" | "startup" | Part>("settings");

  mount() {
    this.restore(false);
    return this.watchView((periodic) => void this.update(periodic));
  }

  openSection(section: string) {
    this.section = section;
    // Storage and backups load on mount. Router starts its own runtime poll.
    if (section === "memory" || section === "advanced" || section === "startup" || section === "models") void this.update();
  }

  update(periodic = false) {
    const section = this.section;
    if (!this.response || this.waiting || this.confirming || this.confirmingPart || section === "general") return;
    if (section === "router") return periodic ? undefined : this.refreshPlacementRuntime();
    if (section === "storage") return periodic || (this.storageTask && active(this.storageTask)) ? undefined : this.loadStorage(false);
    if (section === "backups") return this.loadBackups();
    return this.background(section, async () => {
      const signal = this.signal;
      const original = this.response;
      if (this.section !== section) return;
      const response = await this.api<SettingsResponse>("settings");
      if (signal.aborted || this.loading || this.waiting || this.confirming || !original || original !== this.response) return;
      if (section === "models") {
        if (section !== this.section || response.configSha === this.routing?.configSha || this.dirtyPart.models || this.dirtyPart.router) return;
        const routing = await this.api<RoutingResponse>("routing?suggest=gpu");
        if (!signal.aborted && section === this.section && original === this.response) this.acceptRouting(routing);
        return;
      }
      this.acceptStartup(response, section === "startup");
      if (this.dirty) {
        // Keep the draft paired with its original SHA until the user saves or discards it.
        this.response = { ...this.response, detected: response.detected, mounts: response.mounts, startup: response.startup, startupOptions: response.startupOptions, extraListeners: response.extraListeners };
      } else {
        if (JSON.stringify(this.response.settings) !== JSON.stringify(response.settings)) this.draft = draftFrom(response.settings);
        this.response = response;
      }
    });
  }

  // Unsaved edits stay unless the saved options changed too.
  private acceptStartup(next: SettingsResponse, replace: boolean) {
    const before = JSON.stringify(this.response?.startupOptions);
    const changed = before !== JSON.stringify(next.startupOptions);
    if (this.startupDraft && this.startupDirty && !(replace && changed)) return;
    if (this.startupDraft && this.startupDirty) this.error = t("startupflags.changed_elsewhere");
    this.startupDraft = next.startupOptions && structuredClone(next.startupOptions);
  }

  private acceptRouting(routing: RoutingResponse) {
    if (this.loading || this.waiting || this.confirmingPart || this.dirtyPart.models || this.dirtyPart.router) return;
    if (JSON.stringify(this.routing) === JSON.stringify(routing)) return;
    this.routing = routing;
    this.routingDraft = routingDraft(routing);
  }

  startPlacementRuntimePolling() {
    if (this.placementRuntimePollTimer === undefined) {
      if (Date.now() - this.lastPlacementPoll >= 5000) void this.refreshPlacementRuntime();
      this.placementRuntimePollTimer = setInterval(() => void this.refreshPlacementRuntime(), 5000);
    }
    return () => {
      clearInterval(this.placementRuntimePollTimer);
      this.placementRuntimePollTimer = undefined;
    };
  }

  async refreshPlacementRuntime() {
    if (!this.routing || this.placementRuntimePolling || (typeof document !== "undefined" && document.hidden)) return;
    this.placementRuntimePolling = true;
    this.lastPlacementPoll = Date.now();
    const signal = this.signal;
    const original = this.routing;
    try {
      const routing = await this.api<RoutingResponse>("routing?suggest=gpu");
      if (!signal.aborted && original === this.routing) {
        this.acceptRouting(routing);
        this.placementRuntime = routing.placementRuntime ?? null;
        this.placementRuntimeError = "";
      }
    } catch (error) {
      if (!signal.aborted) {
        this.placementRuntimeError = error instanceof Error ? error.message : t("managersettingsstoresvelte.could_not_refresh_runtime_gpu_status");
        if (error instanceof ManagerError && [401, 403].includes(error.status)) this.fail(error);
      }
    } finally {
      this.placementRuntimePolling = false;
    }
  }

  override lock() {
    super.lock();
    clearInterval(this.placementRuntimePollTimer);
    this.placementRuntimePollTimer = undefined;
    this.response = this.draft = this.startupDraft = this.task = this.routing = this.routingDraft = undefined;
    this.placementRuntime = null;
    this.lastPlacementPoll = -Infinity;
    this.placementRuntimeError = "";
    this.confirming = false;
    this.confirmingPart = "";
    this.newGroupName = "";
    this.backupsConfirming = false;
    this.backups = [];
    this.backupsLoaded = false;
    this.backupsError = "";
    this.storageDevices = [];
    this.storageItems = [];
    this.storageLoaded = false;
    this.storageError = "";
    this.storageTask = undefined;
    this.storageTaskAction = undefined;
    this.login = false;
  }

  override dispose() {
    super.dispose();
    clearInterval(this.placementRuntimePollTimer);
    this.placementRuntimePollTimer = undefined;
  }

  // After a completed save, a card whose unsaved edits conflict keeps its old
  // state, so its next save is refused as stale.
  private conflict = "";
  protected async refresh(saved?: Part | "settings" | "startup" | "none") {
    const [response, routing] = await Promise.all([
      this.api<SettingsResponse>("settings"),
      this.api<RoutingResponse>("routing?suggest=gpu"),
    ]);
    if (response.configSha !== routing.configSha) throw new Error(t("managersettingsstoresvelte.configuration_changed_during_refresh_please_retry"));
    const keepConflict = (merge: () => void) => {
      try {
        merge();
        return "";
      } catch (e) {
        if (!saved || saved === "none") throw e;
        return e instanceof Error ? e.message : String(e);
      }
    };
    const next = routingDraft(routing);
    const routingConflict = keepConflict(() => {
      if (saved && this.routingDraft && this.routingSaved) mergeRouting(this.routingSaved, this.routingDraft, next, saved);
    });
    let draft = draftFrom(response.settings);
    const settingsConflict = keepConflict(() => {
      if (saved && saved !== "settings" && this.draft && this.response)
        draft = mergeSettings(draftFrom(this.response.settings), this.draft, draft);
    });
    if (!settingsConflict) {
      if (saved === "startup") this.startupDraft = undefined;
      this.acceptStartup(response, true);
      this.draft = draft;
      this.response = response;
    }
    if (!routingConflict) {
      this.routing = routing;
      this.routingDraft = next;
      this.placementRuntime = routing.placementRuntime ?? null;
    }
    this.conflict = settingsConflict || routingConflict;
    if (saved && this.section === "backups") void this.loadBackups();
    if (saved && this.storageOpen) void this.loadStorage(false);
  }

  async loadBackups() {
    if (this.backupsLoading || this.backupsConfirming) return;
    const signal = this.signal;
    this.backupsLoading = true;
    this.backupsError = "";
    try {
      const response = await this.api<{ backups: ConfigBackup[] }>("backups");
      if (signal.aborted || this.backupsConfirming) return;
      this.backups = response.backups ?? [];
      this.backupsLoaded = true;
    } catch (error) {
      if (signal.aborted) return;
      this.backupsError = t("backups.load_error");
      if (error instanceof ManagerError && [401, 403].includes(error.status)) this.fail(error);
    } finally { this.backupsLoading = false; }
  }

  async deleteBackups(ids: string[]) {
    if (!ids.length || this.backupsLoading) return false;
    this.backupsLoading = true;
    this.backupsError = "";
    try {
      await this.api("backups", { ids });
    } catch (error) {
      this.backupsError = t("backups.delete_error");
      if (error instanceof ManagerError && [401, 403].includes(error.status)) this.fail(error);
      return false;
    } finally { this.backupsLoading = false; }
    this.backupsConfirming = false;
    await this.loadBackups();
    return true;
  }

  async loadStorage(includeItems = true) {
    if (this.storageLoading || !this.storageOpen) return;
    const signal = this.signal;
    this.storageLoading = true;
    if (includeItems) this.storageError = "";
    try {
      const [devices, items] = await Promise.all([
        this.api<{ devices: StorageDevice[] }>("storage"),
        includeItems ? this.api<{ items: StorageItem[] }>("storage/leftovers") : undefined,
      ]);
      if (signal.aborted) return;
      this.storageDevices = devices.devices ?? [];
      if (items) {
        this.storageItems = items.items ?? [];
        this.storageLoaded = true;
      }
    } catch (error) {
      if (signal.aborted) return;
      this.storageError = error instanceof Error ? error.message : t("managersettingsstoresvelte.could_not_load_storage");
      if (error instanceof ManagerError && [401, 403].includes(error.status)) this.fail(error);
    } finally {
      this.storageLoading = false;
    }
  }

  async findStorageDuplicates() {
    if (this.storageLoading) return;
    this.storageLoading = true;
    this.storageError = "";
    try {
      this.trackStorageTask(await this.api<Task>("storage/duplicates", {}), "scan");
    } catch (error) {
      this.storageError = error instanceof Error ? error.message : t("managersettingsstoresvelte.could_not_start_duplicate_scan");
      if (error instanceof ManagerError && [401, 403].includes(error.status)) this.fail(error);
    } finally {
      this.storageLoading = false;
    }
  }

  async deleteStorage(identities: string[]) {
    if (!identities.length || this.storageLoading) return false;
    this.storageLoading = true;
    this.storageError = "";
    try {
      this.trackStorageTask(await this.api<Task>("storage/delete", { identities }), "delete");
      return true;
    } catch (error) {
      this.storageError = error instanceof Error ? error.message : t("managersettingsstoresvelte.could_not_start_deletion");
      if (error instanceof ManagerError && [401, 403].includes(error.status)) this.fail(error);
      return false;
    } finally {
      this.storageLoading = false;
    }
  }

  async cancelStorageTask() {
    if (!this.storageTask || !active(this.storageTask)) return;
    try {
      await this.api("tasks/" + encodeURIComponent(this.storageTask.id) + "/cancel", {});
      await this.poll();
    } catch (error) {
      this.storageError = error instanceof Error ? error.message : t("managersettingsstoresvelte.could_not_cancel_task");
    }
  }

  private trackStorageTask(task: Task, action: "scan" | "delete") {
    this.storageTask = task;
    this.storageTaskAction = action;
    if (active(task)) this.watchUpdates();
    else queueMicrotask(() => void this.loadStorage());
  }

  private watchUpdates() {
    this.watchTasks(
      () => this.waiting || (!!this.storageTask && active(this.storageTask)),
      async () => {
        if (this.waiting) return this.run(() => this.poll());
        const signal = this.signal;
        const message = t("managersettingsstoresvelte.could_not_update_storage_task");
        try {
          await this.poll();
          if (this.storageError === message) this.storageError = "";
        } catch (error) {
          if (error instanceof ManagerError && [401, 403].includes(error.status)) throw error;
          if (!signal.aborted) this.storageError = message;
        }
      },
    );
  }

  // Discarding one card keeps the other card's unsaved edits.
  discardPart(part: Part) {
    if (!this.routingDraft || !this.routingSaved) return;
    restoreRoutingPart(this.routingDraft, this.routingSaved, part);
    this.error = this.notice = "";
  }

  savePart(part: Part) {
    this.confirmingPart = "";
    const d = this.routingDraft;
    if (!d || !this.routing || !this.routingSaved || !this.dirtyPart[part] || this.invalidPart[part] || this.waiting)
      return;
    const sha = this.routing.configSha;
    const payload = part === "models" ? modelsPayload(d, sha, this.routingSaved) : routerPayload(d, sha);
    this.scope = part;
    return this.run(() => this.submit("routing", payload));
  }

  discard() {
    if (this.response) this.draft = draftFrom(this.response.settings);
    this.error = this.notice = "";
  }

  save() {
    this.confirming = false;
    if (!this.dirty || this.invalid || this.waiting || !this.response || !this.draft) return;
    const payload = {
      configSha: this.response.configSha,
      settings: settingsFrom(this.draft),
    };
    this.scope = "settings";
    return this.run(() => this.submit("settings", payload));
  }

  discardStartup() {
    this.startupDraft = this.response?.startupOptions && structuredClone(this.response.startupOptions);
    this.error = this.notice = "";
  }

  saveStartup() {
    if (!this.startupDirty || this.startupInvalid || this.waiting || !this.response) return;
    const payload = { configSha: this.response.configSha, startup: $state.snapshot(this.startupDraft) };
    this.scope = "startup";
    return this.run(() => this.submit("startup", payload));
  }

  private async submit(path: string, payload: object) {
    try {
      this.task = await this.api<Task>(path, payload);
    } catch (e) {
      if (!(e instanceof ManagerError && e.status === 409)) throw e;
      await this.refresh("none");
      this.error = t("managersettingsstoresvelte.the_configuration_changed_latest_settings_loaded_review_them_before_saving_");
      return;
    }
    if (this.waiting) this.watchUpdates();
    else await this.finish(this.task);
  }

  private async poll() {
    const signal = this.signal;
    const storage = this.storageTask;
    const save = this.task;
    const list = await this.api<Task[]>("tasks");
    if (signal.aborted) return;
    if (storage && storage === this.storageTask && active(storage)) {
      const current = list?.find((item) => item.id === storage.id);
      this.storageTask = current;
      if (!current) this.storageError = t("managersettingsstoresvelte.the_storage_task_is_no_longer_available");
      else if (!active(current)) void this.loadStorage();
    }
    if (!this.waiting || this.task !== save) return;
    const task = list?.find((t) => t.id === this.task?.id);
    if (!task) {
      this.task = undefined;
      await this.refresh("none");
      this.error = t("managersettingsstoresvelte.the_task_is_no_longer_available_review_the_current_settings");
      return;
    }
    this.task = task;
    if (!active(task)) await this.finish(task);
  }

  unloadAndContinue() {
    return this.run(async () => {
      const current = await this.api<RoutingResponse>("routing?suggest=gpu");
      const models = current.running ?? [];
      if (!models.length) { this.error = t("managersettingsstoresvelte.no_loaded_models_are_blocking_the_config_update"); return; }
      await this.api("unload-models", { models });
      if (this.routing) this.routing = { ...this.routing, running: models };
      await this.poll();
    });
  }

  private async finish(task: Task) {
    await this.refresh(task.state === "done" ? this.scope : "none");
    const what = this.scope === "startup" ? t("startupflags.startup_flags") : task.kind !== "routing" ? t("managersettingsstoresvelte.settings") : this.scope === "models" ? t("managersettingsstoresvelte.models_and_groups") : t("managersettingsstoresvelte.router");
    if (task.state === "done") {
      this.notice = t("managersettingsstoresvelte.saved", { what });
      if (this.conflict) this.error = t("managersettingsstoresvelte.conflict", { conflict: this.conflict });
    } else
      this.error =
        task.error ||
        task.message ||
        (task.state === "cancelled" ? t("managersettingsstoresvelte.update_cancelled", { what }) : t("managersettingsstoresvelte.update_failed", { what }));
  }
}
