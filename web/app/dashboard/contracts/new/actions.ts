'use server';

/**
 * Server Actions for contract creation.
 * These run server-side — IPFS credentials and API tokens never reach the browser.
 */

import { cookies } from 'next/headers';
import {
  createContract,
  prepareCreateContract,
  submitSignedContractTx,
  uploadContractPDF,
  checkWageAnomaly,
} from '../../../../lib/api';

function getToken(): string {
  const store = cookies();
  return store.get('workledger_token')?.value ?? '';
}

export async function uploadContractAction(
  formData: FormData
): Promise<{ success: true; cid: string; hash: string } | { success: false; error: string }> {
  try {
    const file = formData.get('file') as File;
    if (!file) return { success: false, error: 'No file provided' };

    const result = await uploadContractPDF(file, getToken());
    return { success: true, ...result };
  } catch (err: any) {
    return { success: false, error: err.message };
  }
}

export async function createContractAction(payload: {
  employerAddress?: string;
  workerIdHash: string;
  jobCategory: string;
  destinationCountry: string;
  currency?: 'USDC' | 'EURC' | 'PYUSD' | 'USDT0';
  monthlySalaryUsdc: number;
  durationMonths: number;
  termsCid: string;
  termsHash: string;
}): Promise<{
  success: true;
  contractId: string;
  stellarTxHash: string;
  fraudScore?: { score: number; flags: string[] };
} | { success: false; error: string }> {
  try {
    const token = getToken();
    const employerAddress =
      payload.employerAddress || cookies().get('workledger_stellar_address')?.value || '';

    const result = await createContract(
      { ...payload, employerAddress },
      token
    );

    return { success: true, ...result };
  } catch (err: any) {
    return { success: false, error: err.message };
  }
}

export async function prepareContractAction(payload: {
  employerAddress: string;
  workerIdHash: string;
  jobCategory: string;
  destinationCountry: string;
  currency?: 'USDC' | 'EURC' | 'PYUSD' | 'USDT0';
  monthlySalaryUsdc: number;
  durationMonths: number;
  termsCid: string;
  termsHash: string;
}): Promise<{ success: true; contractId: string; unsignedXdr: string } | { success: false; error: string }> {
  try {
    const data = await prepareCreateContract(payload, getToken());
    return { success: true, ...data };
  } catch (err: any) {
    return { success: false, error: err.message };
  }
}

export async function submitSignedContractAction(
  signedXdr: string
): Promise<{ success: true; stellarTxHash: string } | { success: false; error: string }> {
  try {
    const data = await submitSignedContractTx(signedXdr, getToken());
    return { success: true, ...data };
  } catch (err: any) {
    return { success: false, error: err.message };
  }
}

export async function checkWageAction(params: {
  jobCategory: string;
  destinationCountry: string;
  monthlySalaryUsdc: number;
  durationMonths: number;
}): Promise<{ success: true; data: any } | { success: false; error: string }> {
  try {
    const data = await checkWageAnomaly(params);
    return { success: true, data };
  } catch (err: any) {
    return { success: false, error: err.message };
  }
}
