// Cards are shown by position ("GPU 0"), as nvidia-smi numbers them. The UUID
// only appears where that position is unknown, and in hover titles.
export function shortGPU(uuid: string): string {
  if (uuid.startsWith("PCI-")) return uuid;
  return uuid.length > 14 ? `${uuid.slice(0, 8)}…${uuid.slice(-4)}` : uuid;
}

export function gpuName(uuid: string, gpus: readonly { uuid: string }[] | undefined): string {
  const wanted = uuid.toLowerCase();
  const index = gpus?.findIndex((gpu) => gpu.uuid.toLowerCase() === wanted) ?? -1;
  return index < 0 ? shortGPU(uuid) : `GPU ${index}`;
}
