/**
 * WorkLedger mobile API client.
 *
 * All requests go through the Go backend. The worker app is read-heavy:
 * most operations are GET requests to verify contracts and view payroll.
 * Write operations (acknowledge, raise dispute) require the worker's
 * PIN-derived signature.
 */

import axios from 'axios';
import { getToken } from './auth';

const BASE_URL = process.env.EXPO_PUBLIC_API_URL ?? 'http://localhost:8080';

const api = axios.create({ baseURL: BASE_URL, timeout: 15_000 });

// Attach JWT on every request
api.interceptors.request.use(async (config) => {
  const token = await getToken();
  if (token) config.headers.Authorization = `Bearer ${token}`;
  return config;
});

// ── Types ─────────────────────────────────────────────────────────────────────

export interface ContractVerifyResponse {
  contractId: string;
  status: string;
  isIntact: boolean;
  jobCategory: string;
  destinationCountry: string;
  monthlySalaryUsdc: number;
  durationMonths: number;
  committedAt: string;
  acknowledgedAt: string | null;
  termsUrl: string;
}

export interface PaymentRecord {
  contractId: string;
  period: number;
  amountPaidStroops: number;
  amountContractedStroops: number;
  stellarTxHash: string;
  isUnderpayment: boolean;
}

export interface DisputeSubmitPayload {
  contractId: string;
  workerIdHash: string;
  claimType: string;
  amountClaimedUsdc: number;
  evidenceCid: string;
  evidenceHash: string;
  workerPinSignature: string;
}

// ── API calls ─────────────────────────────────────────────────────────────────

/**
 * Verify a contract by ID.
 * This is the public endpoint called after QR scan — no auth required.
 */
export async function verifyContract(contractId: string): Promise<ContractVerifyResponse> {
  const { data } = await api.get<ContractVerifyResponse>(
    `/api/v1/contracts/${contractId}/verify`,
    // No auth header for this endpoint
    { headers: { Authorization: '' } }
  );
  return data;
}

/**
 * Acknowledge a contract.
 * Called after the worker confirms the QR + PIN flow.
 */
export async function acknowledgeContract(contractId: string): Promise<{ stellarTxHash: string }> {
  const { data } = await api.post(`/api/v1/contracts/${contractId}/acknowledge`);
  return data;
}

/**
 * Get payment history for a contract.
 */
export async function getPaymentHistory(contractId: string): Promise<PaymentRecord[]> {
  const { data } = await api.get<PaymentRecord[]>(
    `/api/v1/contracts/${contractId}/payments`
  );
  return data;
}

/**
 * Raise a dispute. The evidence package must already be uploaded to IPFS.
 */
export async function raiseDispute(payload: DisputeSubmitPayload): Promise<{ disputeId: string }> {
  const { data } = await api.post('/api/v1/disputes', payload);
  return data;
}

/**
 * Upload evidence files to IPFS via the backend proxy.
 * Returns the IPFS CID and SHA-256 hash.
 */
export async function uploadEvidence(
  formData: FormData
): Promise<{ cid: string; hash: string }> {
  const { data } = await api.post('/api/v1/ipfs/upload', formData, {
    headers: { 'Content-Type': 'multipart/form-data' },
  });
  return data;
}
