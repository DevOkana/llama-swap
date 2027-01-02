import { t } from "$lib/i18n/index.svelte.js";
import type { SplitPlan } from "./manager";
import type { ReplicaSetting } from "./modelEditor";
// Routing as llama-swap reads it: groups (who unloads or loads whom), per-model ttl,
// and the router. The capacity router needs each model's memory in MiB; the
// manager fills it from the same estimate it shows before a download.

export type ModelCapacity = {
  id: string;
  group: string;
  vramMiB: number;
  ramMiB: number;
  cpuMiB: number;
  lazyMiB?: number;
  suggestedFlags?: string[];
  suggestedVramMiB?: number;
  suggestedRamMiB?: number;
  current: Record<string, number> | null;
  ttl: number; // as written; -1 = globalTTL
  ctx: number;
  kvType: string;
  estimated: boolean;
  note?: string;
  maxReplicas?: number;
  replicaQueueThreshold?: number;
  placementSingleMiB?: number;
  suggestedSingleMiB?: number;
  suggestedSplit?: SplitPlan;
  splitNote?: string;
  files?: string[];
  assetBytes?: number;
  placementSplitMiB?: Record<string, number>;
};
export type GroupFlags = { swap: boolean; exclusive: boolean; persistent: boolean; loadTogether: boolean };
export type GroupSpec = GroupFlags & { members: string[] | null };
export type GroupRow = GroupFlags & { name: string; members: string[] };
export type RoutingResponse = {
  configSha: string;
  use: string;
  pools: Record<string, number> | null;
  proposedPools: { vram: number; ram: number };
  models: ModelCapacity[] | null;
  groups: Record<string, GroupSpec> | null;
  globalTTL: number;
  placement?: { checkHostMemory?: boolean; gpus: { uuid: string; capacityMiB: number; capacityAuto?: boolean; marginMiB: number; externalMiB: number }[] } | null;
  detectedGPUs?: { index: number; uuid: string; name: string; vramMiB: number }[];
  running?: string[];
  placementRuntime?: {
    models?: { model: string; replicaSettings?: Record<string, ReplicaSetting> }[];
    gpus?: { uuid: string; usedBytes?: number | null; reservedBytes?: number | null; effectiveBytes?: number | null; externalBytes?: number; memoryFresh?: boolean; unavailableReason?: string }[];
    instances?: { model: string; gpus: string[]; state: string; role: string }[];
  } | null;
};
export type ModelRow = {
  id: string;
  group: string;
  ttl: number | null; // null = globalTTL
  vram: number;
  ram: number;
  estimated: boolean;
  estimate: string;
  cpuMiB: number;
  fallback: boolean;
  lazyMiB: number;
  suggestion?: { flags: string; vram: number; ram: number };
  maxReplicas?: number;
  replicaQueueThreshold?: number;
  placementSingleMiB?: number;
  suggestedSingleMiB?: number;
  suggestedSplit?: SplitPlan;
  splitNote?: string;
  files?: string[];
  assetBytes?: number;
  placementSplitMiB?: Record<string, number>;
};

export function routingDraft(r: RoutingResponse) {
  const models = r.models ?? [];
  const pools = { vram: r.pools?.vram ?? r.proposedPools.vram, ram: r.pools?.ram ?? r.proposedPools.ram };
  return {
    use: r.use === "capacity" ? "capacity" : "group",
    placement: r.placement ? { ...r.placement } : null,
    detectedGPUs: r.detectedGPUs ?? [],
    running: r.running ?? [],
    placementRuntime: r.placementRuntime ?? null,
    pools,
    groups: Object.entries(r.groups ?? {}).map(([name, g]): GroupRow => ({
      name,
      swap: g.swap,
      exclusive: g.exclusive,
      persistent: g.persistent,
      loadTogether: g.loadTogether,
      members: g.members ?? [],
    })),
    rows: models.map((m): ModelRow => ({
      id: m.id,
      group: m.group,
      ttl: m.ttl < 0 ? null : m.ttl,
      // Estimated models always take the current estimate; the others
      // keep a saved value or take the whole VRAM pool so they run alone.
      vram: m.estimated ? m.vramMiB : (m.current?.vram ?? pools.vram),
      ram: m.estimated ? m.ramMiB : (m.current?.ram ?? 0),
      estimated: m.estimated,
      cpuMiB: m.cpuMiB,
      lazyMiB: m.lazyMiB ?? 0,
      suggestion: m.suggestedFlags && m.suggestedVramMiB && m.suggestedRamMiB
        ? { flags: m.suggestedFlags.join(" "), vram: m.suggestedVramMiB, ram: m.suggestedRamMiB }
        : undefined,
      maxReplicas: m.maxReplicas,
      replicaQueueThreshold: m.replicaQueueThreshold,
      placementSingleMiB: m.placementSingleMiB,
      suggestedSingleMiB: m.suggestedSingleMiB,
      suggestedSplit: m.suggestedSplit,
      splitNote: m.splitNote,
      files: m.files,
      assetBytes: m.assetBytes,
      placementSplitMiB: m.placementSplitMiB,
      fallback: !m.estimated && m.current?.vram == null,
      estimate: m.estimated ? t("managerrouting.estimate_context", { count: Math.round(m.ctx / 1024), kv: m.kvType }) : m.note || t("managerrouting.not_estimated"),
    })),
    // Keep manual RAM reservations even when no weights are offloaded.
    usesRam: r.pools?.ram != null || models.some((m) => (m.estimated && m.cpuMiB > 0) || m.current?.ram != null),
  };
}
export type RoutingDraft = ReturnType<typeof routingDraft>;

export function groupMembers(rows: ModelRow[]) {
  const members = new Map<string, Set<string>>();
  for (const { id, group } of rows) {
    if (!group) continue;
    let ids = members.get(group);
    if (!ids) {
      ids = new Set();
      members.set(group, ids);
    }
    ids.add(id);
  }
  return members;
}

// Preserve file order and append newly assigned models in row order.
export function groupSpecs(d: RoutingDraft): Record<string, GroupSpec> {
  const assigned = groupMembers(d.rows);
  return Object.fromEntries(
    d.groups.map((g) => {
      const current = assigned.get(g.name);
      const members = current ? g.members.filter((id) => current.delete(id)) : [];
      if (current) members.push(...current);
      return [g.name, { swap: g.swap, exclusive: g.exclusive, persistent: g.persistent, loadTogether: g.loadTogether, members }];
    }),
  );
}

export function restoreRoutingPart(d: RoutingDraft, saved: RoutingDraft, part: "models" | "router") {
  const rows = new Map(saved.rows.map((r) => [r.id, r]));
  if (part === "models") d.groups = saved.groups.map((g) => ({ ...g, members: [...g.members] }));
  else {
    d.use = saved.use;
    if (d.placement) d.placement.checkHostMemory = saved.placement?.checkHostMemory;
  }
  for (const row of d.rows) {
    const original = rows.get(row.id);
    if (!original) continue;
    if (part === "models") {
      row.group = original.group;
      row.ttl = original.ttl;
    } else row.vram = original.vram;
  }
}

const modelsPart = (d: RoutingDraft) => ({
  groups: groupSpecs(d),
  ttls: Object.fromEntries(d.rows.map((r) => [r.id, r.ttl ?? -1])),
});
// The editor keeps model rows in server order. Compare only the editable
// fields, without constructing and serializing two payloads per keystroke.
export function modelsDirty(d: RoutingDraft, saved: RoutingDraft) {
  return d.groups.length !== saved.groups.length || d.rows.length !== saved.rows.length ||
    d.groups.some((g, i) => {
      const old = saved.groups[i];
      return g.name !== old.name || g.swap !== old.swap || g.exclusive !== old.exclusive || g.persistent !== old.persistent || g.loadTogether !== old.loadTogether;
    }) ||
    d.rows.some((r, i) => {
      const old = saved.rows[i];
      return r.id !== old.id || r.group !== old.group || r.ttl !== old.ttl;
    });
}

export function routerDirty(d: RoutingDraft, saved: RoutingDraft) {
  return d.use !== saved.use || !!d.placement?.checkHostMemory !== !!saved.placement?.checkHostMemory || d.rows.length !== saved.rows.length ||
    d.rows.some((r, i) => !r.estimated && r.vram !== saved.rows[i].vram);
}

// Groups and ttls; only what changed is sent, so the file keeps its layout.
export function modelsPayload(d: RoutingDraft, configSha: string, saved: RoutingDraft) {
  const now = modelsPart(d);
  const before = modelsPart(saved);
  const ttls = Object.fromEntries(Object.entries(now.ttls).filter(([id, t]) => before.ttls[id] !== t));
  const groupsChanged = JSON.stringify(now.groups) !== JSON.stringify(before.groups);
  return { configSha, ttls, ...(groupsChanged ? { groups: now.groups } : {}) };
}

// The router; pools and capacities only with the capacity router.
export function routerPayload(d: RoutingDraft, configSha: string) {
  if (d.use !== "capacity") return { configSha, use: d.use, pools: {}, models: {}, ...(d.placement ? { confirmPlacementExit: true } : {}) };
  if (d.placement) return { configSha, use: d.use, checkHostMemory: d.placement.checkHostMemory };
  const pool = (vram: number, ram: number) => (d.usesRam ? { vram, ram } : { vram });
  return {
    configSha,
    use: d.use,
    pools: pool(d.pools.vram, d.pools.ram),
    models: Object.fromEntries(d.rows.map((r) => [r.id, pool(r.vram, r.ram)])),
  };
}

export function addGroup(d: RoutingDraft, name: string) {
  d.groups.push({ name, swap: true, exclusive: true, persistent: false, loadTogether: false, members: [] });
}

// Swap runs one member at a time, so it excludes loading them together.
export function setGroupFlag(g: GroupRow, flag: keyof GroupFlags, on: boolean) {
  g[flag] = on;
  if (on && flag === "swap") g.loadTogether = false;
  if (on && flag === "loadTogether") g.swap = false;
}

export function toggleMember(row: ModelRow, group: string) {
  row.group = row.group === group ? "" : group;
}

export function removeGroup(d: RoutingDraft, name: string) {
  d.groups = d.groups.filter((g) => g.name !== name);
  for (const r of d.rows) if (r.group === name) r.group = "";
}

export function modelsError(d: RoutingDraft) {
  const names = d.groups.map((g) => g.name);
  if (names.some((n) => !/^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/.test(n)))
    return t("managerrouting.group_names");
  if (new Set(names).size !== names.length) return t("managerrouting.each_group_needs_a_unique_name");
  for (const r of d.rows)
    if (r.ttl !== null && !(Number.isInteger(r.ttl) && r.ttl >= 0))
      return t("managerrouting.idle_unload", { model: r.id });
  return "";
}

export function routerError(d: RoutingDraft) {
  if (d.use !== "capacity" || d.placement) return "";
  for (const r of d.rows) {
    if (!Number.isInteger(r.vram) || r.vram < 0) return t("managerrouting.whole_mib", { model: r.id });
    if (r.vram > d.pools.vram) return t("managerrouting.vram_exceeded", { model: r.id });
  }
  return "";
}

export function secondCopyLabel(row: ModelRow, runtime?: RoutingResponse["placementRuntime"]) {
  if (row.maxReplicas !== 2) return t("managerrouting.off");
  if (row.replicaQueueThreshold !== undefined) return row.replicaQueueThreshold === 0 ? t("managerrouting.estimated_savings") : t("managerrouting.from_waiting", { count: row.replicaQueueThreshold });
  const setting = runtime?.models?.find(model => model.model === row.id)?.replicaSettings?.["placement.replicaQueueThreshold"];
  if (setting?.source === "measured" && setting.value === undefined) return t("managerrouting.not_worthwhile");
  return setting?.value === undefined ? t("managerrouting.pending") : t("managerrouting.automatic_waiting", { count: setting.value });
}
