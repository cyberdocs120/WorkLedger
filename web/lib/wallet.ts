/**
 * Browser Stellar wallet integration for employers:
 *  - Varial (formerly Freighter) via @stellar/freighter-api
 *  - MetaMask (with Stellar Snap / default Stellar network support)
 */

import { isConnected, requestAccess, signTransaction } from '@stellar/freighter-api';

export type WalletProvider = 'varial' | 'metamask';

export type SupportedCurrency = 'USDC' | 'EURC' | 'PYUSD' | 'USDT0';

export const SUPPORTED_CURRENCIES: { code: SupportedCurrency; label: string }[] = [
  { code: 'USDC', label: 'USDC (Circle USD)' },
  { code: 'EURC', label: 'EURC (Circle Euro)' },
  { code: 'PYUSD', label: 'PYUSD (PayPal USD)' },
  { code: 'USDT0', label: 'USDT0 (Omnichain USD)' },
];

export interface ConnectedWallet {
  provider: WalletProvider;
  address: string;
}

interface EthereumProvider {
  request: (args: { method: string; params?: unknown[] | Record<string, unknown> }) => Promise<unknown>;
}

const STELLAR_SNAP_ID = 'npm:@stellar/metamask-snap';

export async function connectEmployerWallet(provider: WalletProvider): Promise<ConnectedWallet> {
  if (provider === 'varial') {
    const conn = await isConnected();
    if (!conn.isConnected) {
      throw new Error('Varial (Freighter) extension is not installed or unlocked.');
    }
    const access = await requestAccess();
    if (access.error || !access.address) {
      throw new Error(access.error ?? 'Failed to access Varial wallet address.');
    }
    return { provider: 'varial', address: access.address };
  }

  const eth = (globalThis as { ethereum?: EthereumProvider }).ethereum;
  if (!eth) {
    throw new Error('MetaMask is not installed.');
  }
  await eth.request({
    method: 'wallet_requestSnaps',
    params: { [STELLAR_SNAP_ID]: {} },
  });
  const address = (await eth.request({
    method: 'wallet_invokeSnap',
    params: {
      snapId: STELLAR_SNAP_ID,
      request: { method: 'getAddress' },
    },
  })) as string;
  if (!address) {
    throw new Error('Failed to retrieve Stellar address from MetaMask.');
  }
  return { provider: 'metamask', address };
}

export async function signSorobanXDR(
  provider: WalletProvider,
  unsignedXdr: string,
  networkPassphrase = 'Test SDF Network ; September 2015'
): Promise<string> {
  if (provider === 'varial') {
    const res = await signTransaction(unsignedXdr, { networkPassphrase });
    if (res.error || !res.signedTxXdr) {
      throw new Error(res.error ?? 'Varial rejected transaction signature.');
    }
    return res.signedTxXdr;
  }

  const eth = (globalThis as { ethereum?: EthereumProvider }).ethereum;
  if (!eth) {
    throw new Error('MetaMask is not available.');
  }
  const signed = (await eth.request({
    method: 'wallet_invokeSnap',
    params: {
      snapId: STELLAR_SNAP_ID,
      request: {
        method: 'signTransaction',
        params: { transaction: unsignedXdr, networkPassphrase },
      },
    },
  })) as { signedTxXdr?: string } | string;

  const signedXdr = typeof signed === 'string' ? signed : signed?.signedTxXdr;
  if (!signedXdr) {
    throw new Error('MetaMask did not return a signed XDR.');
  }
  return signedXdr;
}
