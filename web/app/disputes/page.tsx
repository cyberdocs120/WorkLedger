/**
 * Disputes management page — regulator and admin view.
 *
 * Shows all open disputes with:
 *  - Claim type badge
 *  - Amount claimed
 *  - IPFS evidence link
 *  - Stellar transaction link
 *  - Status update actions
 */

import { cookies } from 'next/headers';
import { listContractDisputes } from '../../lib/api';
import { DisputeStatusBadge } from '../components/DisputeStatusBadge';

// In production this page fetches all disputes paginated; here we show by contract
export default async function DisputesPage({
  searchParams,
}: {
  searchParams: { contractId?: string };
}) {
  const token = cookies().get('workledger_token')?.value ?? '';
  const contractId = searchParams.contractId;

  const disputes = contractId ? await listContractDisputes(contractId, token) : [];

  return (
    <div className="max-w-5xl mx-auto py-10 px-4">
      <h1 className="text-2xl font-bold text-gray-900 mb-6">Disputes</h1>

      {disputes.length === 0 ? (
        <div className="rounded-lg bg-gray-50 border border-dashed p-12 text-center text-gray-500">
          {contractId ? 'No disputes for this contract' : 'Enter a contract ID in the URL to view disputes'}
        </div>
      ) : (
        <div className="space-y-4">
          {disputes.map((d) => (
            <div key={d.disputeId} className="rounded-lg border bg-white shadow-sm p-5">
              <div className="flex items-start justify-between">
                <div>
                  <span className="text-xs font-mono text-gray-400">{d.disputeId.slice(0, 16)}…</span>
                  <h3 className="text-base font-semibold text-gray-800 mt-1">
                    {d.claimType.replace(/([A-Z])/g, ' $1').trim()}
                  </h3>
                  {d.amountClaimedStroops > 0 && (
                    <p className="text-sm text-gray-600 mt-0.5">
                      Claimed: ${(d.amountClaimedStroops / 10_000_000).toFixed(2)} USDC
                    </p>
                  )}
                </div>
                <DisputeStatusBadge status={d.status} />
              </div>

              <div className="mt-3 flex flex-wrap gap-3 text-xs">
                <a
                  href={`https://ipfs.io/ipfs/${d.evidenceCid}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-blue-600 underline hover:text-blue-800"
                >
                  View Evidence (IPFS)
                </a>
                <a
                  href={`https://stellar.expert/explorer/testnet/tx/${d.stellarTxHash}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-blue-600 underline hover:text-blue-800"
                >
                  View on Stellar Explorer
                </a>
                <span className="text-gray-400">
                  Raised: {new Date(d.raisedAt).toLocaleDateString()}
                </span>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
