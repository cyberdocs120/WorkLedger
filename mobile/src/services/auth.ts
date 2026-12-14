/**
 * Worker authentication via PIN-derived Ed25519 key.
 *
 * Workers do not have Stellar wallets or seed phrases.
 * A signing key is derived from:
 *   seed = SHA-256(worker_id_hash + ":" + pin)
 *   keypair = Ed25519.fromSeed(seed)
 *
 * The public key is registered with the Go backend during onboarding.
 * The private key is never stored — re-derived on demand from the PIN.
 *
 * Session JWTs are stored in Expo SecureStore (hardware-backed on Android 6+).
 */

import * as SecureStore from 'expo-secure-store';
import * as ed from '@noble/ed25519';
import { sha256 } from '@noble/hashes/sha256';
import { bytesToHex, hexToBytes, utf8ToBytes } from '@noble/hashes/utils';

const TOKEN_KEY = 'workledger_jwt';
const WORKER_ID_KEY = 'workledger_worker_id_hash';
const PUBLIC_KEY_KEY = 'workledger_public_key';

// ── Token management ──────────────────────────────────────────────────────────

export async function getToken(): Promise<string | null> {
  return SecureStore.getItemAsync(TOKEN_KEY);
}

export async function setToken(token: string): Promise<void> {
  await SecureStore.setItemAsync(TOKEN_KEY, token);
}

export async function clearToken(): Promise<void> {
  await SecureStore.deleteItemAsync(TOKEN_KEY);
}

// ── Worker identity ───────────────────────────────────────────────────────────

export async function getWorkerIDHash(): Promise<string | null> {
  return SecureStore.getItemAsync(WORKER_ID_KEY);
}

export async function setWorkerIDHash(hash: string): Promise<void> {
  await SecureStore.setItemAsync(WORKER_ID_KEY, hash);
}

export async function getRegisteredPublicKey(): Promise<string | null> {
  return SecureStore.getItemAsync(PUBLIC_KEY_KEY);
}

// ── Key derivation ────────────────────────────────────────────────────────────

/**
 * Derive a 32-byte Ed25519 seed from worker ID hash and PIN.
 * seed = SHA-256(worker_id_hash + ":" + pin)
 *
 * Uses @noble/hashes (pure JS, no native module required).
 */
function deriveSeed(workerIdHash: string, pin: string): Uint8Array {
  const material = utf8ToBytes(`${workerIdHash}:${pin}`);
  return sha256(material);
}

/**
 * Derive the Ed25519 public key for registration during onboarding.
 * Returns a base64-encoded public key.
 */
export async function derivePublicKey(workerIdHash: string, pin: string): Promise<string> {
  const seed = deriveSeed(workerIdHash, pin);
  const pubKey = await ed.getPublicKeyAsync(seed);
  return Buffer.from(pubKey).toString('base64');
}

// ── Signing ───────────────────────────────────────────────────────────────────

/**
 * Sign a payload with the PIN-derived Ed25519 key.
 * Returns a base64-encoded Ed25519 signature.
 *
 * The PIN is used only in-memory and is not stored anywhere.
 */
export async function signWithPIN(
  payload: string,
  workerIdHash: string,
  pin: string
): Promise<string> {
  const seed = deriveSeed(workerIdHash, pin);
  const msgBytes = utf8ToBytes(payload);
  const signature = await ed.signAsync(msgBytes, seed);
  return Buffer.from(signature).toString('base64');
}

/**
 * Verify a signature against the registered public key.
 * Used by the Go backend — this client-side version is for self-checks only.
 */
export async function verifySignature(
  payload: string,
  signatureBase64: string,
  publicKeyBase64: string
): Promise<boolean> {
  try {
    const msgBytes = utf8ToBytes(payload);
    const sig = Buffer.from(signatureBase64, 'base64');
    const pubKey = Buffer.from(publicKeyBase64, 'base64');
    return await ed.verifyAsync(sig, msgBytes, pubKey);
  } catch {
    return false;
  }
}
