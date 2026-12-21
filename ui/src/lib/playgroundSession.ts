const SESSION_ALPHABET = "abcdefghijklmnopqrstuvwxyz0123456789";
const SESSION_SUFFIX_LENGTH = 5;

function createPlaygroundSessionID(): string {
  const alphabetLength = SESSION_ALPHABET.length;
  const maxValidByte = 255 - (256 % alphabetLength);
  let suffix = "";
  const byte = new Uint8Array(1);
  while (suffix.length < SESSION_SUFFIX_LENGTH) {
    // Reject bytes above the last full alphabet cycle so every character is
    // equally likely; a rejected byte is replaced by a fresh one.
    crypto.getRandomValues(byte);
    if (byte[0] <= maxValidByte) suffix += SESSION_ALPHABET[byte[0] % alphabetLength];
  }
  return `lspg-${suffix}`;
}

// Module initialization runs once per UI load, so every Playground request
// made by this page shares one session identifier.
export const playgroundSessionID = createPlaygroundSessionID();

export const playgroundSessionHeaders = {
  "X-Session-ID": playgroundSessionID,
} as const;

export function playgroundRequestHeaders(gpuOverride = ""): Record<string, string> {
  return {
    ...playgroundSessionHeaders,
    ...(gpuOverride ? { "X-Llama-Swap-GPU": gpuOverride } : {}),
  };
}
