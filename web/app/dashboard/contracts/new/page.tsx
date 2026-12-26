/**
 * New contract page — employer creates and commits a labour contract.
 *
 * Flow:
 *  1. Employer fills out the form (job details, salary, duration).
 *  2. Employer uploads the signed contract PDF.
 *     - Server Action uploads to IPFS and returns CID + SHA-256 hash.
 *  3. Wage anomaly check runs live as the employer types the salary.
 *     - Shows reference range and flags below-minimum wages.
 *  4. Employer submits → Server Action calls Go API → contract committed on-chain.
 *  5. QR code is generated from the contract ID for the worker's paper contract.
 */

'use client';

import { useState, useTransition } from 'react';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import {
  createContractAction,
  prepareContractAction,
  submitSignedContractAction,
  uploadContractAction,
  checkWageAction,
} from './actions';
import { FraudScoreIndicator } from '../../../components/FraudScoreIndicator';
import { WageReferenceCard } from '../../../components/WageReferenceCard';
import { ContractQRCode } from '../../../components/ContractQRCode';
import { WalletConnectButton } from '../../../components/WalletConnectButton';
import {
  signSorobanXDR,
  SUPPORTED_CURRENCIES,
  type ConnectedWallet,
  type SupportedCurrency,
} from '../../../../lib/wallet';

const JOB_CATEGORIES = [
  'DomesticWork', 'Construction', 'Agriculture', 'Healthcare',
  'Manufacturing', 'Hospitality', 'Transport', 'Other',
] as const;

const COUNTRIES = [
  { code: 'SA', label: 'Saudi Arabia' },
  { code: 'AE', label: 'United Arab Emirates' },
  { code: 'QA', label: 'Qatar' },
  { code: 'KW', label: 'Kuwait' },
  { code: 'MY', label: 'Malaysia' },
  { code: 'TH', label: 'Thailand' },
  { code: 'SG', label: 'Singapore' },
];

const schema = z.object({
  workerIdHash: z
    .string()
    .length(64, 'Must be a 64-character SHA-256 hex string')
    .regex(/^[0-9a-f]+$/, 'Must be hex'),
  jobCategory: z.enum(JOB_CATEGORIES),
  destinationCountry: z.string().length(2),
  currency: z.enum(['USDC', 'EURC', 'PYUSD', 'USDT0']).default('USDC'),
  monthlySalaryUsdc: z.coerce.number().positive('Salary must be positive'),
  durationMonths: z.coerce.number().int().min(1).max(60),
});

type FormValues = z.infer<typeof schema>;

export default function NewContractPage() {
  const [isPending, startTransition] = useTransition();
  const [uploadedCID, setUploadedCID] = useState<string | null>(null);
  const [uploadedHash, setUploadedHash] = useState<string | null>(null);
  const [fraudScore, setFraudScore] = useState<{ score: number; flags: string[] } | null>(null);
  const [wageCheck, setWageCheck] = useState<any>(null);
  const [createdContractId, setCreatedContractId] = useState<string | null>(null);
  const [wallet, setWallet] = useState<ConnectedWallet | null>(null);
  const [walletError, setWalletError] = useState<string | null>(null);

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: { durationMonths: 12, monthlySalaryUsdc: 400, currency: 'USDC' },
  });

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;

    const formData = new FormData();
    formData.append('file', file);

    const result = await uploadContractAction(formData);
    if (result.success) {
      setUploadedCID(result.cid);
      setUploadedHash(result.hash);
    }
  };

  const handleSalaryBlur = async () => {
    const { jobCategory, destinationCountry, monthlySalaryUsdc, durationMonths } = form.getValues();
    if (!jobCategory || !destinationCountry || !monthlySalaryUsdc) return;

    const result = await checkWageAction({ jobCategory, destinationCountry, monthlySalaryUsdc, durationMonths });
    if (result.success) setWageCheck(result.data);
  };

  const onSubmit = (values: FormValues) => {
    if (!uploadedCID || !uploadedHash) {
      alert('Please upload the signed contract PDF first.');
      return;
    }

    setWalletError(null);
    startTransition(async () => {
      if (wallet) {
        try {
          const prep = await prepareContractAction({
            ...values,
            employerAddress: wallet.address,
            termsCid: uploadedCID,
            termsHash: uploadedHash,
          });
          if (!prep.success) {
            setWalletError(prep.error);
            return;
          }
          const signedXdr = await signSorobanXDR(wallet.provider, prep.unsignedXdr);
          const submitted = await submitSignedContractAction(signedXdr);
          if (!submitted.success) {
            setWalletError(submitted.error);
            return;
          }
          setCreatedContractId(prep.contractId);
          return;
        } catch (err) {
          setWalletError(err instanceof Error ? err.message : 'Wallet signing failed');
          return;
        }
      }

      const result = await createContractAction({
        ...values,
        termsCid: uploadedCID,
        termsHash: uploadedHash,
      });

      if (result.success) {
        setCreatedContractId(result.contractId);
        setFraudScore(result.fraudScore ?? null);
      }
    });
  };

  if (createdContractId) {
    return (
      <div className="max-w-lg mx-auto py-12 px-4 space-y-6">
        <div className="rounded-lg bg-green-50 border border-green-200 p-5">
          <h2 className="text-lg font-semibold text-green-800">Contract registered on-chain</h2>
          <p className="text-sm text-green-700 mt-1">ID: <code>{createdContractId}</code></p>
        </div>

        {fraudScore && <FraudScoreIndicator score={fraudScore.score} flags={fraudScore.flags} />}

        <div className="rounded-lg bg-white border p-5 space-y-3">
          <h3 className="font-semibold text-gray-800">Worker QR Code</h3>
          <p className="text-sm text-gray-500">
            Print this QR code on the worker's paper contract. They scan it to verify
            the terms on-chain before travelling.
          </p>
          <ContractQRCode contractId={createdContractId} />
        </div>
      </div>
    );
  }

  return (
    <div className="max-w-2xl mx-auto py-10 px-4">
      <h1 className="text-2xl font-bold text-gray-900 mb-2">Register Labour Contract</h1>
      <p className="text-sm text-gray-500 mb-4">
        The contract will be committed to the blockchain. The terms cannot be changed after submission.
      </p>
      <div className="mb-8 flex flex-col gap-2 rounded-lg border bg-slate-50 p-4">
        <span className="text-xs font-medium text-slate-600">
          Employer Signing Wallet (optional — sign directly with Varial or MetaMask)
        </span>
        <WalletConnectButton onConnect={setWallet} />
        {walletError && <p className="text-xs text-red-600">{walletError}</p>}
      </div>

      <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-6">

        {/* Worker ID Hash */}
        <div>
          <label className="block text-sm font-medium text-gray-700 mb-1">
            Worker ID Hash <span className="text-gray-400">(SHA-256 of national ID)</span>
          </label>
          <input
            {...form.register('workerIdHash')}
            className="w-full font-mono text-sm border rounded-lg px-3 py-2 focus:ring-2 focus:ring-blue-500 outline-none"
            placeholder="64-character hex string"
          />
          {form.formState.errors.workerIdHash && (
            <p className="text-red-600 text-xs mt-1">{form.formState.errors.workerIdHash.message}</p>
          )}
        </div>

        {/* Job Category */}
        <div className="grid grid-cols-2 gap-4">
          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">Job Category</label>
            <select
              {...form.register('jobCategory')}
              className="w-full border rounded-lg px-3 py-2 focus:ring-2 focus:ring-blue-500 outline-none"
            >
              <option value="">Select…</option>
              {JOB_CATEGORIES.map((c) => (
                <option key={c} value={c}>{c.replace(/([A-Z])/g, ' $1').trim()}</option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">Destination Country</label>
            <select
              {...form.register('destinationCountry')}
              className="w-full border rounded-lg px-3 py-2 focus:ring-2 focus:ring-blue-500 outline-none"
            >
              <option value="">Select…</option>
              {COUNTRIES.map((c) => (
                <option key={c.code} value={c.code}>{c.label}</option>
              ))}
            </select>
          </div>
        </div>

        {/* Salary + Currency + Duration */}
        <div className="grid grid-cols-3 gap-4">
          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">
              Monthly Salary
            </label>
            <input
              {...form.register('monthlySalaryUsdc')}
              type="number"
              step="0.01"
              className="w-full border rounded-lg px-3 py-2 focus:ring-2 focus:ring-blue-500 outline-none"
              onBlur={handleSalaryBlur}
            />
          </div>
          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">Currency</label>
            <select
              {...form.register('currency')}
              className="w-full border rounded-lg px-3 py-2 focus:ring-2 focus:ring-blue-500 outline-none"
            >
              {SUPPORTED_CURRENCIES.map((c: { code: SupportedCurrency; label: string }) => (
                <option key={c.code} value={c.code}>{c.code}</option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">Duration (months)</label>
            <input
              {...form.register('durationMonths')}
              type="number"
              min={1}
              max={60}
              className="w-full border rounded-lg px-3 py-2 focus:ring-2 focus:ring-blue-500 outline-none"
            />
          </div>
        </div>

        {/* Wage reference card */}
        {wageCheck && <WageReferenceCard data={wageCheck} />}

        {/* Contract PDF upload */}
        <div>
          <label className="block text-sm font-medium text-gray-700 mb-1">
            Signed Contract PDF
          </label>
          <input
            type="file"
            accept="application/pdf"
            onChange={handleFileChange}
            className="block w-full text-sm text-gray-600 file:mr-4 file:py-2 file:px-4 file:border file:rounded-lg file:text-sm file:font-medium file:bg-blue-50 file:text-blue-700 hover:file:bg-blue-100"
          />
          {uploadedCID && (
            <p className="text-xs text-gray-400 mt-1 font-mono">
              Uploaded: {uploadedCID.slice(0, 24)}…
            </p>
          )}
        </div>

        <button
          type="submit"
          disabled={isPending || !uploadedCID}
          className="w-full bg-blue-700 text-white rounded-lg py-3 font-semibold text-sm disabled:opacity-50 hover:bg-blue-800 transition-colors"
        >
          {isPending ? 'Committing to blockchain…' : 'Register Contract On-Chain'}
        </button>
      </form>
    </div>
  );
}
