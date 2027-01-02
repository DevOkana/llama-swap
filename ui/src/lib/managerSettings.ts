import { t, intlLocale } from "$lib/i18n/index.svelte.js";
import type { Disk, Template } from "./manager";

export const kvTypes = ["f16", "bf16", "q8_0", "q5_1", "q5_0", "q4_1", "q4_0"];
export type Directory = Pick<Disk, "id" | "label" | "path"> & { kind?: "gguf" | "assets" };
export type Mount = Pick<Disk, "path" | "freeBytes" | "totalBytes"> & {
  device: string;
  fstype: string;
  readOnly: boolean;
  kind: "ssd" | "hdd" | "";
};

// A new dir for a detected disk: id from the mount name, label from the disk
// kind, path = the mount. All three stay editable.
export function dirFromMount(mount: Mount, dirs: Directory[]): Directory {
  const base =
    (mount.path === "/" ? "root" : mount.path.split("/").filter(Boolean).pop()!)
      .toLowerCase()
      .replace(/[^a-z0-9_-]+/g, "-")
      .replace(/^[-_]+/, "")
      .slice(0, 28) || "disk";
  let id = base;
  for (let n = 2; dirs.some((d) => d.id === id); n++) id = base + "-" + n;
  const kind = mount.kind.toUpperCase();
  const label = kind && !dirs.some((d) => d.label === kind) ? kind : kind ? kind + " " + id : id;
  return { id, label, path: mount.path, kind: "gguf" };
}
type Command = Omit<Template, "name"> & { cmd: string; ttl: number };
export type Settings = {
  dirs: Directory[];
  vramGiB: number;
  ramGiB: number;
  freeMarginPercent: number;
  downloadLimitMBps?: number;
  allowedFlags: string[];
  templates: Record<string, Command>;
};
type WireSettings = Omit<Settings, "dirs" | "templates" | "allowedFlags" | "downloadLimitMBps"> & {
  downloadLimitMBps?: number;
  dirs: Directory[] | null;
  templates: Record<string, Command> | null;
  allowedFlags: string[] | null;
};
export type SettingsResponse = {
  configSha: string;
  settings: WireSettings;
  detected?: { vramGiB?: number; ramGiB?: number; ramUsedGiB?: number; ramCacheGiB?: number; gpu?: string; gpus?: { index: number; uuid: string; name: string; vramMiB: number }[] };
  groups: string[];
  mounts: Mount[];
  startup?: Startup;
  startupOptions?: StartupOptions;
  extraListeners?: { address: string; open: boolean; error?: string }[];
};
export type StartupOptions = { extraListen: string[]; watchConfig: boolean };
export type Startup = {
  config: string;
  configDir: string;
  listen: string;
  tlsCertFile: string;
  tlsKeyFile: string;
  listenTailcat: string;
  watchConfig: boolean;
};

export function draftFrom(settings: WireSettings) {
  return {
    dirs: (settings.dirs ?? []).map(({ id, label, path, kind }) => ({ id, label, path, kind: kind || "gguf" })),
    ramGiB: settings.ramGiB,
    vramGiB: settings.vramGiB,
    freeMarginPercent: settings.freeMarginPercent,
    downloadLimitMBps: settings.downloadLimitMBps,
    flags: (settings.allowedFlags ?? []).join(", "),
    templates: Object.entries(settings.templates ?? {}).map(([name, t]) => ({
      name,
      cmd: t.cmd,
      group: t.group,
      ttl: t.ttl,
      defaultCtx: t.defaultCtx,
      maxCtx: t.maxCtx,
      kvTypes: [...(t.kvTypes ?? [])],
    })),
  };
}
export type Draft = ReturnType<typeof draftFrom>;

export function clampDefaultContext(template: Draft["templates"][number]) {
  if (Number.isFinite(template.maxCtx) && template.defaultCtx > template.maxCtx) {
    template.defaultCtx = template.maxCtx;
  }
}

export function settingsFrom(draft: Draft): Settings {
  const { dirs, vramGiB, ramGiB, freeMarginPercent, downloadLimitMBps, flags, templates } = draft;
  return {
    dirs,
    vramGiB,
    ramGiB,
    freeMarginPercent,
    ...(downloadLimitMBps === undefined ? {} : { downloadLimitMBps }),
    allowedFlags: flags
      .split(",")
      .map((f) => f.trim())
      .filter(Boolean),
    templates: Object.fromEntries(templates.map(({ name, ...values }) => [name, values])),
  };
}

export function startupError({ extraListen }: StartupOptions) {
  for (const address of extraListen) {
    const [, port] = /^(?:\[[^\s\]]+\]|[^\s:/[\]]*):(\d{1,5})$/.exec(address) ?? [];
    if (!port || +port < 1 || +port > 65535) return t("startupflags.address_format");
  }
  return new Set(extraListen).size === extraListen.length ? "" : t("startupflags.address_repeated");
}

export function validationError(d: Draft, downloadRequired = false) {
  const ids = d.dirs.map((row) => row.id);
  if (ids.some((id) => !/^[a-z0-9][a-z0-9_-]{0,31}$/.test(id)))
    return t("managersettings.disk_id_format");
  if (new Set(ids).size !== ids.length) return t("managersettings.each_disk_needs_a_unique_id");
  if (d.dirs.some((row) => !/^(?:\/|[A-Za-z]:[\\/]|\\\\[^\\]+\\[^\\]+)/.test(row.path))) return t("managersettings.enter_an_absolute_path_for_each_disk");
  const limit = d.downloadLimitMBps;
  if (limit == null ? downloadRequired : limit < 0 || limit > 10000 || !Number.isInteger(limit * 10))
    return t("settings.download_error");
  if (
    ![d.ramGiB, d.vramGiB, d.freeMarginPercent].every((v) => Number.isFinite(v) && v >= 0) ||
    d.freeMarginPercent > 100
  )
    return t("managersettings.check_limits");
  if (new Set(d.templates.map((t) => t.name)).size !== d.templates.length) return t("managersettings.each_template_needs_a_unique_name");
  for (const template of d.templates) {
    if (!/^[a-z0-9][a-z0-9_-]{0,31}$/.test(template.name))
      return t("managersettings.template_name_format");
    if (!template.cmd.trim() || !template.group || !template.kvTypes.length)
      return t("managersettings.template_group_command", { name: template.name });
    if (![template.ttl, template.defaultCtx, template.maxCtx].every((n) => Number.isInteger(n) && n >= 0) || template.defaultCtx < 512 || template.defaultCtx > template.maxCtx)
      return t("managersettings.template_ttl_context", { name: template.name });
  }
  return "";
}

export function detectionLabel(value?: number, device?: string) {
  const memory =
    value && value > 0 ? value.toLocaleString(intlLocale(), { maximumFractionDigits: 2 }) + " GiB" : t("common.unknown");
  return t("managersettings.detected", { memory: memory + (device ? ", " + device : "") });
}
