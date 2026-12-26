'use client';

import { useState } from 'react';
import {
  connectEmployerWallet,
  type ConnectedWallet,
  type WalletProvider,
} from '@/lib/wallet';

interface Props {
  onConnect: (wallet: ConnectedWallet) => void;
}

export function WalletConnectButton({ onConnect }: Props) {
  const [wallet, setWallet] = useState<ConnectedWallet | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState<WalletProvider | null>(null);

  async function handleConnect(provider: WalletProvider) {
    setError(null);
    setLoading(provider);
    try {
      const connected = await connectEmployerWallet(provider);
      setWallet(connected);
      onConnect(connected);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Wallet connection failed');
    } finally {
      setLoading(null);
    }
  }

  if (wallet) {
    return (
      <div className="inline-flex items-center gap-2 rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-1.5 text-xs font-medium text-emerald-800">
        <span className="h-2 w-2 rounded-full bg-emerald-500" />
        <span>{wallet.provider === 'varial' ? 'Varial' : 'MetaMask'}:</span>
        <code className="font-mono">
          {wallet.address.slice(0, 6)}...{wallet.address.slice(-4)}
        </code>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={() => handleConnect('varial')}
          disabled={loading !== null}
          className="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
        >
          {loading === 'varial' ? 'Connecting...' : 'Connect Varial'}
        </button>
        <button
          type="button"
          onClick={() => handleConnect('metamask')}
          disabled={loading !== null}
          className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50 disabled:opacity-50"
        >
          {loading === 'metamask' ? 'Connecting...' : 'Connect MetaMask'}
        </button>
      </div>
      {error && <p className="text-xs text-red-600">{error}</p>}
    </div>
  );
}
