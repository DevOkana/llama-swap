import { expect, test, type Locator } from "@playwright/test";

const gpu0 = "GPU-11111111-1111-1111-1111-111111111111";
const gpu1 = "GPU-22222222-2222-2222-2222-222222222222";

async function expectNoHorizontalOverflow(fieldset: Locator) {
  await expect(fieldset).toBeVisible();
  const box = await fieldset.evaluate((element) => {
    const rect = element.getBoundingClientRect();
    const children = Array.from(element.querySelectorAll("input, select")).map((child) => child.getBoundingClientRect());
    return {
      scrollWidth: element.scrollWidth,
      clientWidth: element.clientWidth,
      left: rect.left,
      right: rect.right,
      childRight: Math.max(rect.left, ...children.map((child) => child.right)),
      viewport: window.innerWidth,
    };
  });
  expect(box.scrollWidth).toBeLessThanOrEqual(box.clientWidth + 1);
  expect(box.left).toBeGreaterThanOrEqual(0);
  expect(box.right).toBeLessThanOrEqual(box.viewport + 1);
  expect(box.childRight).toBeLessThanOrEqual(box.right + 1);
}

test.describe("desktop", () => {
  test.use({ viewport: { width: 1280, height: 800 } });

  test("placement fields fit and keep full GPU identities", async ({ page }) => {
    await page.goto("/browser-tests/model-placement.html");
    const fieldset = page.getByRole("group", { name: "GPU and memory" });
    await expectNoHorizontalOverflow(fieldset);
    await expect(fieldset.getByText("Memory on GPU 0")).toBeVisible();
    await expect(fieldset.getByLabel(/Single-GPU memory/)).toHaveAttribute("type", "text");
  });

  test("saving contexts to disk is off until it has a limit", async ({ page }) => {
    await page.goto("/browser-tests/model-placement.html");
    const toggle = page.getByRole("switch", { name: "Save contexts to disk" });
    const review = page.getByRole("button", { name: /Review/ });
    await expect(toggle).not.toBeChecked();
    await toggle.click();
    await expect(review).toBeDisabled();
    await page.getByLabel("Disk space (MiB)").fill("20480");
    await review.click();
    await expect(page.getByTestId("changes")).toHaveText('{"placement.savedContextsMiB":"20480"}');
  });
});

test.describe("mobile 390px", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("placement fields fit without horizontal overflow", async ({ page }) => {
    await page.goto("/browser-tests/model-placement.html");
    await expectNoHorizontalOverflow(page.getByRole("group", { name: "GPU and memory" }));
  });
});

test("edits and review keep placement values as strings", async ({ page }) => {
  await page.goto("/browser-tests/model-placement.html");
  const fieldset = page.getByRole("group", { name: "GPU and memory" });
  const single = fieldset.getByLabel(/Single-GPU memory/);
  const secondCopy = page.getByRole("switch", { name: /Open a second copy/ });
  const protection = fieldset.getByLabel(/Eviction protection/);
  const splits = [0, 1].map((index) => fieldset.locator("label").filter({ hasText: `Memory on GPU ${index}` }).locator("input"));

  await single.fill("8192");
  await secondCopy.click();
  await protection.selectOption({ label: "Protected" });
  await fieldset.getByLabel("Default GPU policy").selectOption("prefer");
  await fieldset.getByRole("button", { name: "GPU 0" }).click();
  for (const split of splits) await split.fill("0");

  expect(await single.inputValue()).toBe("8192");
  for (const split of splits) expect(await split.inputValue()).toBe("0");

  await page.getByRole("button", { name: /Review changes/ }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("Review changes")).toBeVisible();
  await expect(dialog.getByText("8,192 MiB", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Up to two copies")).toBeVisible();
  await expect(dialog.getByText("Protected", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Memory on GPU 0")).toBeVisible();

  const changes = JSON.parse((await page.getByTestId("changes").textContent()) ?? "{}");
  expect(changes["placement.singleMiB"]).toBe("8192");
  expect(changes["placement.maxReplicas"]).toBe("2");
  expect(changes["placement.protected"]).toBe("true");
  expect(changes["placement.policy.mode"]).toBe("prefer");
  expect(changes["placement.policy.gpus"]).toBe(gpu0);
  expect(changes[`placement.splitMiB.${gpu0}`]).toBe("0");
  expect(changes[`placement.splitMiB.${gpu1}`]).toBe("0");
});

test("legacy models hide GPU placement fields", async ({ page }) => {
  await page.goto("/browser-tests/model-placement.html?legacy=1");
  await expect(page.getByRole("group", { name: "GPU and memory" })).toHaveCount(0);
  await expect(page.getByText("Idle timeout (seconds)")).toBeVisible();
});


test("replica settings appear only for two copies and show automatic values", async ({ page }) => {
  await page.goto("/browser-tests/model-placement.html");
  const secondCopy = page.getByRole("switch", { name: /Open a second copy/ });
  const rule = page.getByRole("group", { name: "Waiting requests before a second copy" });
  await expect(rule).toHaveCount(0);
  await secondCopy.click();
  await expect(rule.getByRole("radio", { name: "Automatic" })).toBeChecked();
  await expect(rule.getByText("from 4 waiting", { exact: false })).toBeVisible();
  await rule.getByText("With a number waiting").click();
  await expect(page.getByRole("button", { name: /Review changes/ })).toBeDisabled();
  await rule.getByRole("textbox").fill("3");
  await expect(page.getByRole("button", { name: /Review changes/ })).toBeEnabled();
  await secondCopy.click();
  await expect(rule).toHaveCount(0);
  await page.getByLabel(/Single-GPU memory/).fill("8192");
  await page.getByRole("button", { name: /Review changes/ }).click();
  const changes = JSON.parse((await page.getByTestId("changes").textContent()) ?? "{}");
  expect(changes["placement.replicaQueueThreshold"]).toBeUndefined();
});

test("a number of waiting requests is saved for the second copy", async ({ page }) => {
  await page.goto("/browser-tests/model-placement.html");
  await page.getByRole("switch", { name: /Open a second copy/ }).click();
  const rule = page.getByRole("group", { name: "Waiting requests before a second copy" });
  await rule.getByText("With a number waiting").click();
  await rule.getByRole("textbox").fill("2");
  await page.getByRole("button", { name: /Review changes/ }).click();
  const changes = JSON.parse((await page.getByTestId("changes").textContent()) ?? "{}");
  expect(changes["placement.maxReplicas"]).toBe("2");
  expect(changes["placement.replicaQueueThreshold"]).toBe("2");
});

test("the second copy can open before anyone waits", async ({ page }) => {
  await page.goto("/browser-tests/model-placement.html");
  const early = page.getByRole("switch", { name: "Open it before anyone has to wait" });
  const review = page.getByRole("button", { name: /Review changes/ });
  await expect(early).toHaveCount(0);
  await page.getByRole("switch", { name: /Open a second copy/ }).click();
  await expect(early).not.toBeChecked();
  await early.click();
  await expect(review).toBeDisabled();
  await page.getByLabel("Recent requests to open the copy early").fill("5");
  await expect(review).toBeDisabled();
  await page.getByLabel("Period for counting those requests (seconds)").fill("120");
  await page.getByLabel("Recent requests to open the copy early").fill("0");
  await expect(early).toBeChecked();
  await expect(review).toBeDisabled();
  await page.getByLabel("Recent requests to open the copy early").fill("5");
  await review.click();
  const changes = JSON.parse((await page.getByTestId("changes").textContent()) ?? "{}");
  expect(changes["placement.replicaProactiveRequests"]).toBe("5");
  expect(changes["placement.replicaProactiveWindowSeconds"]).toBe("120");
});

test("a model's abilities come from its repository and from asking it", async ({ page }) => {
  const asked: string[] = [];
  await page.route("**/v1/chat/completions", async (route) => {
    const body = route.request().postDataJSON();
    asked.push(body.model);
    const content = body.messages[0].content;
    if (Array.isArray(content)) return route.fulfill({ status: 500, json: { error: { message: "image input is not supported" } } });
    await route.fulfill({ json: { choices: [{ message: body.tools
      ? { tool_calls: [{ function: { name: "get_weather", arguments: '{"city":"Lisbon"}' } }] }
      : { content: "6, Lisbon" } }] } });
  });
  await page.goto("/browser-tests/model-placement.html");
  const group = page.getByRole("group", { name: "What the model can do" });
  await group.getByRole("button", { name: "Read repository" }).click();
  await expect(group.getByRole("checkbox", { name: "Reasoning" })).toBeChecked();
  await expect(group.getByLabel("Repository tags")).toHaveValue("gguf, license:mit");
  await page.getByRole("button", { name: "Ask the model" }).click();
  await expect(page.getByText("Confirmed: Function Calling.")).toBeVisible();
  await expect(group.getByRole("checkbox", { name: "Function Calling" })).toBeChecked();
  await expect(group.getByRole("checkbox", { name: "Reasoning" })).not.toBeChecked();
  expect(new Set(asked)).toEqual(new Set(["placement-model"]));
  await page.getByRole("button", { name: /Review/ }).click();
  await expect(page.getByTestId("changes")).toHaveText('{"capabilities.tools":"true","source.repo":"owner/repo","source.tags":"gguf, license:mit"}');
});

test("a model that cannot be asked keeps its abilities", async ({ page }) => {
  await page.route("**/v1/chat/completions", (route) => route.fulfill({ status: 503, json: { error: { message: "out of memory" } } }));
  await page.goto("/browser-tests/model-placement.html");
  await page.getByRole("checkbox", { name: "Embeddings" }).check();
  await page.getByRole("button", { name: "Ask the model" }).click();
  await expect(page.getByRole("alert")).toContainText("out of memory");
  await expect(page.getByRole("checkbox", { name: "Embeddings" })).toBeChecked();
});
