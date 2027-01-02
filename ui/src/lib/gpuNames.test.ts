import { expect, it } from "vitest";
import { gpuName } from "./gpuNames";
import { inflightGPUDisplay } from "./inflight";

const gpus = [{ uuid: "GPU-aaaaaaaa-0000-0000-0000-00000000aaaa" }, { uuid: "GPU-bbbbbbbb-0000-0000-0000-00000000bbbb" }];

it("names a card by its position and keeps the UUID only when it is unknown", () => {
  expect(gpuName(gpus[1].uuid, gpus)).toBe("GPU 1");
  expect(gpuName(gpus[1].uuid.toUpperCase(), gpus)).toBe("GPU 1");
  expect(gpuName(gpus[1].uuid, undefined)).toBe("GPU-bbbb…bbbb");
});

it("names requests from the scheduler's cards while performance data is missing", () => {
  expect(inflightGPUDisplay([gpus[0].uuid, gpus[1].uuid], [], gpus)).toEqual({
    label: "GPU 0 + GPU 1",
    title: `${gpus[0].uuid}; ${gpus[1].uuid}`,
  });
});

it("keeps a PCI address whole", () => {
  expect(gpuName("PCI-0000:c4:00.0", undefined)).toBe("PCI-0000:c4:00.0");
});
