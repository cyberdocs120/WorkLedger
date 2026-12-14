/**
 * ContractQRCode — renders a printable QR code linking to the
 * mobile app's verify endpoint for a given contract ID.
 *
 * The QR value is simply the contract ID. The mobile app knows to
 * call GET /api/v1/contracts/:id/verify when it scans a WorkLedger QR.
 */

'use client';

import { useEffect, useRef } from 'react';

interface Props {
  contractId: string;
}

const APP_SCHEME = process.env.NEXT_PUBLIC_APP_SCHEME ?? 'workledger';

export function ContractQRCode({ contractId }: Props) {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    // Dynamic import keeps QRCode out of the server bundle
    import('qrcode').then((QRCode) => {
      if (canvasRef.current) {
        QRCode.toCanvas(canvasRef.current, contractId, {
          width: 220,
          margin: 2,
          color: { dark: '#1A1A2E', light: '#FFFFFF' },
        });
      }
    });
  }, [contractId]);

  const download = () => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const link = document.createElement('a');
    link.download = `workledger-contract-${contractId.slice(0, 8)}.png`;
    link.href = canvas.toDataURL();
    link.click();
  };

  return (
    <div className="flex flex-col items-center gap-3">
      <canvas ref={canvasRef} className="rounded-lg border" />
      <p className="text-xs text-gray-400 font-mono text-center max-w-xs break-all">
        {contractId}
      </p>
      <button
        onClick={download}
        className="text-sm text-blue-700 underline hover:text-blue-900"
      >
        Download QR PNG
      </button>
    </div>
  );
}
