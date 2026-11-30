import { createHash, createHmac, randomBytes, randomInt, timingSafeEqual } from "node:crypto";

/** Crockford base32 without I, L, O, U. Matches the protocol pairing_code pattern. */
const ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";

/** New pairing code for display, e.g. "7KQ2-M9XD". About 40 bits. */
export function generatePairingCode(): string {
  let s = "";
  for (let i = 0; i < 8; i++) s += ALPHABET[randomInt(ALPHABET.length)];
  return `${s.slice(0, 4)}-${s.slice(4)}`;
}

export function normalizePairingCode(code: string): string {
  return code.replace(/-/g, "").toUpperCase();
}

/**
 * Pairing codes are low-entropy, so they are stored as a keyed HMAC, not a
 * plain hash: a leaked database alone cannot be brute-forced back to codes.
 */
export function hashPairingCode(secret: Buffer, code: string): string {
  return createHmac("sha256", secret).update(normalizePairingCode(code)).digest("hex");
}

/** Device token: 256 random bits. Only its SHA-256 is stored. */
export function generateDeviceToken(): string {
  return `dt_${randomBytes(32).toString("base64url")}`;
}

export function hashDeviceToken(token: string): string {
  return createHash("sha256").update(token).digest("hex");
}

export function safeEqual(a: string, b: string): boolean {
  const ba = Buffer.from(a);
  const bb = Buffer.from(b);
  return ba.length === bb.length && timingSafeEqual(ba, bb);
}

export function bearerToken(header: string | undefined): string | null {
  const m = /^Bearer\s+(\S+)$/i.exec(header ?? "");
  return m ? m[1] : null;
}
