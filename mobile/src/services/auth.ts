/**
 * Worker authentication via PIN-derived Ed25519 key.
 *
 * Workers do not have Stellar wallets or seed phrases.
 * Instead, a signing key is derived from:
 *   key = Ed25519.fromSeed(SHA-256(worker_id_hash + ":" + pin))
 *
 * The derived public key is registered with the Go backend during onboarding.
 * The private key is never stored — it is re-derived on demand from the PIN.
 *
 * The JWT token is issued by the Go backend after verifying the worker's
 * identity against the registered public key.
 *
 * Session tokens are stored in Expo SecureStore (hardware-backed on Android 6+).
 */

import * as SecureStore from 'expo-secure-store';

const TOKEN_KEY = 'workledger_jwt';
const WORKER_ID_KEY = 'workledger_worker_id_hash';

export async function getToken(): Promise<string | null> {
  return SecureStore.getItemAsync(TOKEN_KEY);
}

export async function setToken(token: string): Promise<void> {
  await SecureStore.setItemAsync(TOKEN_KEY, token);
}

export async function clearToken(): Promise<void> {
  await SecureStore.deleteItemAsync(TOKEN_KEY);
}

export async function getWorkerIDHash(): Promise<string | null> {
  return SecureStore.getItemAsync(WORKER_ID_KEY);
}

export async function setWorkerIDHash(hash: string): Promise<void> {
  await SecureStore.setItemAsync(WORKER_ID_KEY, hash);
}

/**
 * Derive an Ed25519 signing key from the worker's ID hash and PIN.
 * The key is derived fresh each time — the private key is never persisted.
 *
 * In production: uses a React Native implementation of Ed25519 (tweetnacl-rn
 * or noble-ed25519 compiled for React Native).
 */
export async function deriveSigningKey(workerIdHash: string, pin: string): Promise<Uint8Array> {
  const encoder = new TextEncoder();
  const material = encoder.encode(`${workerIdHash}:${pin}`);
  const hash = await crypto.subtle.digest('SHA-256', material);
  return new Uint8Array(hash); // 32-byte seed for Ed25519 key derivation
}

/**
 * Sign a payload with the PIN-derived key.
 * Returns a base64-encoded Ed25519 signature.
 */
export async function signWithPIN(payload: string, workerIdHash: string, pin: string): Promise<string> {
  const seed = await deriveSigningKey(workerIdHash, pin);
  // TODO: plug in noble-ed25519 or tweetnacl
  // const keypair = ed25519.generateKeyPairFromSeed(seed);
  // const sig = ed25519.sign(new TextEncoder().encode(payload), keypair.secretKey);
  // return btoa(String.fromCharCode(...sig));
  //
  // Stubbed — returns deterministic placeholder for scaffold
  const stubSig = btoa(`stub:${payload.slice(0, 16)}:${workerIdHash.slice(0, 8)}`);
  return stubSig;
}
