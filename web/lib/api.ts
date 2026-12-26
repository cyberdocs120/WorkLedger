/**
 * Web dashboard API client (employer + regulator).
 * Server Actions call these functions server-side so credentials never
 * reach the browser.
 */

import axios from 'axios';

const client = axios.create({
  baseURL: process.env.API_URL ?? 'http://localhost:8080',
  timeout: 15_000,
});

export interface LabourContract {
  contractId: string;
  employerAddress: string;
  workerIdHash: string;
  termsCid: string;
  termsHash: string;
  jobCategory: string;
  destinationCountry: string;
  monthlySalaryStroops: number;
  durationMonths: number;
  committedAt: string;
  acknowledgedAt: string | null;
  status: string;
  stellarTxHash: string;
  fraudScore: number | null;
  fraudFlags: string[];
}

export interface CreateContractPayload {
  employerAddress: string;
  workerIdHash: string;
  termsCid: string;
  termsHash: string;
  jobCategory: string;
  destinationCountry: string;
  currency?: 'USDC' | 'EURC' | 'PYUSD' | 'USDT0';
  monthlySalaryUsdc: number;
  durationMonths: number;
}

export interface Dispute {
  disputeId: string;
  contractId: string;
  claimType: string;
  amountClaimedStroops: number;
  status: string;
  raisedAt: string;
  resolvedAt: string | null;
  evidenceCid: string;
  stellarTxHash: string;
}

// ── Contracts ─────────────────────────────────────────────────────────────────

export async function createContract(
  payload: CreateContractPayload,
  token: string
): Promise<{ contractId: string; stellarTxHash: string }> {
  const { data } = await client.post('/api/v1/contracts', payload, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return data;
}

export async function prepareCreateContract(
  payload: CreateContractPayload,
  token: string
): Promise<{ contractId: string; unsignedXdr: string }> {
  const { data } = await client.post('/api/v1/contracts/prepare', payload, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return data;
}

export async function submitSignedContractTx(
  signedXdr: string,
  token: string
): Promise<{ stellarTxHash: string }> {
  const { data } = await client.post(
    '/api/v1/contracts/submit-signed',
    { signedXdr },
    { headers: { Authorization: `Bearer ${token}` } }
  );
  return data;
}

export async function getContract(contractId: string, token: string): Promise<LabourContract> {
  const { data } = await client.get(`/api/v1/contracts/${contractId}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return data;
}

export async function listEmployerContracts(
  employerAddress: string,
  token: string
): Promise<LabourContract[]> {
  const { data } = await client.get(`/api/v1/employers/${employerAddress}/contracts`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return data;
}

// ── Disputes ──────────────────────────────────────────────────────────────────

export async function listContractDisputes(
  contractId: string,
  token: string
): Promise<Dispute[]> {
  const { data } = await client.get(`/api/v1/contracts/${contractId}/disputes`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return data;
}

export async function updateDisputeStatus(
  disputeId: string,
  status: string,
  token: string,
  resolutionCid?: string
): Promise<void> {
  await client.patch(
    `/api/v1/disputes/${disputeId}/status`,
    { status, resolutionCid },
    { headers: { Authorization: `Bearer ${token}` } }
  );
}

// ── IPFS ──────────────────────────────────────────────────────────────────────

export async function uploadContractPDF(
  file: File,
  token: string
): Promise<{ cid: string; hash: string }> {
  const form = new FormData();
  form.append('file', file);
  const { data } = await client.post('/api/v1/ipfs/upload', form, {
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'multipart/form-data',
    },
  });
  return data;
}

// ── Fraud scoring ─────────────────────────────────────────────────────────────

export interface WageAnomalyResult {
  isAnomalous: boolean;
  percentile: number;
  referenceMinUsdc: number;
  referenceMedianUsdc: number;
  referenceMaxUsdc: number;
  flags: string[];
}

export async function checkWageAnomaly(params: {
  jobCategory: string;
  destinationCountry: string;
  monthlySalaryUsdc: number;
  durationMonths: number;
}): Promise<WageAnomalyResult> {
  // Calls ML service via Go API proxy
  const { data } = await client.post('/api/v1/ml/wage-anomaly', params);
  return data;
}
