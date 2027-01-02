import { expect, test } from "@playwright/test";

test("registration keeps an explicitly selected GPU", async ({ page }) => {
  let body: Record<string, unknown> | undefined;
  await page.route("**/api/manager/register/context", async (route) => {
    await route.fulfill({ json: { name: "q35", ctx: 32768, ctxPerSlot: 32768, sequences: 1, estimate: { fit: "ok", vramGiB: 12, ramGiB: 1 } } });
  });
  await page.route("**/api/manager/register/preview", async (route) => {
    body = route.request().postDataJSON();
    await route.fulfill({ json: {
      name: "q35", diff: "+model q35 on GPU-1", configSha: "cfg", planSha: "plan", ctx:32768, ctxPerSlot:32768, sequences:1,
      gpuModels: [{id:"q35",uuid:"GPU-1",pool:"gpu1",capacityMiB:12000,fits:true}],
    }});
  });
  await page.goto("/browser-tests/gpu-register.html");
  await page.locator("select").first().selectOption("GPU-1");
  await expect(page.getByLabel("Capacity pool for GPU 1")).toHaveCount(0);
  await page.getByRole("button", { name: "Validate and preview" }).click();
  await expect(page.getByRole("heading", { name: "GPU assignment preview" })).toBeVisible();
  expect(body?.gpu).toBe("GPU-1");
  expect(body?.gpuPools).toEqual({});
});

test("registration asks for a pool only when the GPU mapping is ambiguous", async ({ page }) => {
  await page.route("**/api/manager/register/context", async (route) => {
    await route.fulfill({ json: { name: "q35", ctx: 32768, ctxPerSlot: 32768, sequences: 1 } });
  });
  await page.goto("/browser-tests/gpu-register.html?ambiguous");
  await page.locator("select").first().selectOption("GPU-1");
  await expect(page.getByLabel("Capacity pool for GPU 1")).toBeVisible();
});

test("registration sends reasoning aliases as one shared model", async ({ page }) => {
  let body: Record<string, unknown> | undefined;
  await page.route("**/api/manager/register/context", async (route) => {
    await route.fulfill({ json: { name: "q35", ctx: 32768, ctxPerSlot: 32768, sequences: 1 } });
  });
  await page.route("**/api/manager/register/preview", async (route) => {
    body = route.request().postDataJSON();
    await route.fulfill({ json: { name: "q35", diff: "+aliases", configSha: "cfg", planSha: "plan", ctx: 32768, ctxPerSlot: 32768, sequences: 1 } });
  });
  await page.goto("/browser-tests/gpu-register.html?one");
  await page.getByLabel("Additional names (comma-separated)").fill("q35-no-thinking");
  await page.getByLabel("Names with reasoning off").fill("q35-no-thinking");
  await page.getByRole("button", { name: "Validate and preview" }).click();
  await expect(page.getByRole("heading", { name: "Review registration" })).toBeVisible();
  expect(body?.aliases).toEqual(["q35-no-thinking"]);
  expect(body?.reasoningOffAliases).toEqual(["q35-no-thinking"]);
});

test("placement registration offers one unpinned Fulcro entry", async ({ page }) => {
  await page.route("**/api/manager/register/context", async (route) => {
    await route.fulfill({ json: { name: "q35", ctx: 32768, ctxPerSlot: 32768, sequences: 1 } });
  });
  await page.goto("/browser-tests/gpu-register.html?placement");
  await expect(page.getByText(/Automatic \(Fulcro\)/)).toBeVisible();
  await expect(page.getByRole("combobox", { name: "GPU" })).toHaveCount(0);
});

test("advanced settings are folded and KV changes recalculate automatic context", async ({ page }) => {
  const kvValues: string[] = [];
  await page.route("**/api/manager/register/context", async (route) => {
    kvValues.push(route.request().postDataJSON().kvType);
    await route.fulfill({ json: { name: "q35", ctx: 32768, ctxPerSlot: 32768, sequences: 1 } });
  });
  await page.goto("/browser-tests/gpu-register.html?one");
  await expect(page.getByText("Advanced settings", { exact: true })).toBeVisible();
  await expect(page.getByLabel("KV cache")).toBeHidden();
  await page.getByText("Advanced settings", { exact: true }).click();
  await expect(page.getByLabel("KV cache")).toBeVisible();
  await page.getByLabel("KV cache").selectOption("f16");
  await expect.poll(() => kvValues.some((value) => value === "f16")).toBe(true);
  await expect(page.getByLabel("Vision projector")).toHaveCount(0);
});

test("registration fills in and sends what the model declares", async ({ page }) => {
  let body: Record<string, unknown> | undefined;
  const plan = { name: "q35", diff: "+model", configSha: "cfg", planSha: "plan", ctx: 32768, ctxPerSlot: 32768, sequences: 1 };
  await page.route("**/api/manager/register/context", (route) => route.fulfill({ json: plan }));
  await page.route("**/api/manager/profile", (route) => route.fulfill({ json: {
    source: { repo: "owner/repo", tags: ["image-text-to-text", "license:mit"] }, capabilities: ["tools", "reasoning"],
  } }));
  await page.route("**/api/manager/register/preview", async (route) => {
    body = route.request().postDataJSON();
    await route.fulfill({ json: plan });
  });
  await page.goto("/browser-tests/gpu-register.html");
  await expect(page.getByRole("checkbox", { name: "Function Calling" })).toBeChecked();
  await expect(page.getByRole("list", { name: "Repository tags" }).getByText("license:mit")).toBeVisible();
  await expect(page.getByRole("checkbox", { name: "Vision" })).toBeDisabled();
  await page.getByRole("checkbox", { name: "Reasoning" }).uncheck();
  await page.getByRole("button", { name: "Validate and preview" }).click();
  await expect(page.getByRole("button", { name: "Apply registration" })).toBeVisible();
  expect(body?.capabilities).toEqual(["tools"]);
  expect(body?.source).toEqual({ repo: "owner/repo", tags: ["image-text-to-text", "license:mit"] });
});

test("a model that does not fit on one GPU is divided only when asked", async ({ page }) => {
  const split = { gpus: [
    { uuid: "GPU-0", layers: 21, needMiB: 15000, reserveMiB: 15360, usableMiB: 23552 },
    { uuid: "GPU-1", layers: 20, needMiB: 14000, reserveMiB: 14336, usableMiB: 23552 },
  ] };
  const estimate = { fit: "ok", arch: "q", weightsGiB: 24, gpuWeightsGiB: 24, cpuWeightsGiB: 0, kvGiB: 3, kvCpuGiB: 0, mmprojGiB: 0, computeGiB: 1, vramGiB: 28, ramGiB: 1, layers: 40, gpuLayers: 40, ctx: 32768, kvType: "q8_0", trainCtx: 0, lazyGiB: 0, hostCopyGiB: 0 };
  const plan = { name: "q35", diff: "+splitMiB", configSha: "cfg", planSha: "plan", ctx: 32768, ctxPerSlot: 32768, sequences: 1, estimate, split };
  let preview: Record<string, unknown> | undefined;
  await page.route("**/api/manager/register/context", (route) => route.request().postDataJSON().split
    ? route.fulfill({ json: plan })
    : route.fulfill({ status: 400, json: { error: "too large", code: "split_available" } }));
  await page.route("**/api/manager/register/preview", (route) => {
    preview = route.request().postDataJSON();
    return route.fulfill({ json: plan });
  });
  await page.goto("/browser-tests/gpu-register.html?placement");
  await expect(page.getByText(/fits divided between two/).first()).toBeVisible();
  await page.getByRole("checkbox", { name: "Divide between two GPUs" }).check();
  await expect(page.getByText("Divided between two GPUs · 28.0 GiB VRAM")).toBeVisible();
  await page.getByRole("button", { name: "Validate and preview" }).click();
  const region = page.getByRole("region", { name: "Divided between two GPUs" });
  await expect(region.getByText("GPU 0: 21 layers, reserves 15.0 of 23.0 GiB")).toBeVisible();
  await expect(region.getByText("GPU 1: 20 layers, reserves 14.0 of 23.0 GiB")).toBeVisible();
  await expect(page.getByText("VRAM of both GPUs")).toBeVisible();
  expect(preview?.split).toBe(true);
});

test("one GPU cannot divide a model", async ({ page }) => {
  await page.route("**/api/manager/register/context", (route) => route.fulfill({ json: { name: "q35", ctx: 32768, ctxPerSlot: 32768, sequences: 1 } }));
  await page.goto("/browser-tests/gpu-register.html?placement&one");
  await expect(page.getByText(/Automatic \(Fulcro\)/)).toBeVisible();
  await expect(page.getByRole("checkbox", { name: "Divide between two GPUs" })).toHaveCount(0);
});
