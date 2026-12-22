import { t } from "$lib/i18n/index.svelte.js";
const ACCEPTED_IMAGE_FORMATS = ["image/jpeg", "image/png", "image/gif", "image/webp"];
const MAX_IMAGE_SIZE = 20 * 1024 * 1024;
const MAX_IMAGES_PER_MESSAGE = 5;

type ImagePasteEvent = {
  clipboardData: { files: ArrayLike<File> } | null;
  preventDefault(): void;
};

export function pasteImageFiles(event: ImagePasteEvent, attach: (files: File[]) => void) {
  if (!event.clipboardData) return;
  const files = Array.from(event.clipboardData.files).filter((file) => file.type.startsWith("image/"));
  if (files.length === 0) return;
  event.preventDefault();
  attach(files);
}

function fileToDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.onerror = () => reject(new Error(t("chatimages.failed_to_read_file")));
    reader.readAsDataURL(file);
  });
}

export async function appendImageFiles(
  files: readonly File[],
  currentImages: () => readonly string[],
  replaceImages: (images: string[]) => void,
  readImage: (file: File) => Promise<string> = fileToDataUrl,
): Promise<string | null> {
  if (currentImages().length + files.length > MAX_IMAGES_PER_MESSAGE) return t("chatimages.image_limit", { count: MAX_IMAGES_PER_MESSAGE });

  for (const file of files) {
    if (!ACCEPTED_IMAGE_FORMATS.includes(file.type)) {
      return t("chatimages.invalid_type", { type: file.type });
    }
    if (file.size > MAX_IMAGE_SIZE) {
      return t("chatimages.too_large", { size: (file.size / 1024 / 1024).toFixed(1) });
    }
  }

  try {
    const dataUrls = await Promise.all(files.map(readImage));
    // Another paste or file selection may have finished during these reads.
    const existing = currentImages();
    if (existing.length + dataUrls.length > MAX_IMAGES_PER_MESSAGE) return t("chatimages.image_limit", { count: MAX_IMAGES_PER_MESSAGE });
    replaceImages([...existing, ...dataUrls]);
    return null;
  } catch (error) {
    return error instanceof Error ? error.message : t("chatimages.failed_to_process_images");
  }
}
