import { intlLocale } from "$lib/i18n/index.svelte.js";
export function formatActivityRange(from: number, to: number, showZone = false): string {
  const dateTime = new Intl.DateTimeFormat(intlLocale(), {
    month: "short", day: "numeric", hour: "numeric", minute: "2-digit",
  });
  const zonedDateTime = new Intl.DateTimeFormat(intlLocale(), {
    month: "short", day: "numeric", hour: "numeric", minute: "2-digit", timeZoneName: "short",
  });
  const start = new Date(from * 1000);
  const end = new Date(to * 1000);
  if (start.getTimezoneOffset() !== end.getTimezoneOffset()) {
    return `${zonedDateTime.format(start)} – ${zonedDateTime.format(end)}`;
  }
  if (showZone) {
    const zone = zonedDateTime.formatToParts(start).find((part) => part.type === "timeZoneName")?.value;
    return `${dateTime.formatRange(start, end)} ${zone ?? ""}`.trimEnd();
  }
  return dateTime.formatRange(start, end);
}
