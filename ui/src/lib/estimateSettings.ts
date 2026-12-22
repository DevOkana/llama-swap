import { t, intlLocale } from "$lib/i18n/index.svelte.js";
import type { Placement, Template } from "./manager";

export function estimateFieldErrors(template: Template, ctx: number, kv: string, policy: Placement["policy"], reserve: number): string[] {
  const errors: string[] = [];
  if (!Number.isInteger(ctx) || ctx < 512 || ctx > template.maxCtx)
    errors.push(t("estimatesettings.context_range", { max: template.maxCtx.toLocaleString(intlLocale()) }));
  if (!template.kvTypes.includes(kv)) errors.push(t("estimatesettings.select_a_kv_cache_type_supported_by_the_template"));
  if (policy !== "manual" && (!Number.isInteger(reserve) || reserve < 0 || reserve > 100))
    errors.push(t("estimatesettings.vram_reserve_must_be_an_integer_between_0_and_100"));
  return errors;
}

export function reserveDescription(policy: Placement["policy"], reserve: number): string {
  if (policy === "balanced" && Number.isInteger(reserve) && reserve >= 0 && reserve <= 100) {
    const effective = Math.max(reserve, 15);
    return reserve < effective
      ? t("estimatesettings.balanced_adjusted", { reserve, effective })
      : t("estimatesettings.balanced_applied", { effective });
  }
  return t("estimatesettings.headroom_for_extra_gpu_allocations_applies_to_automatic_moves_only");
}
