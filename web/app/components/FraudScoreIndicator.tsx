/**
 * FraudScoreIndicator — displays the ML risk score for a contract.
 *
 * Score ranges:
 *   0.0–0.3  → Low risk (green)
 *   0.3–0.6  → Medium risk (amber) — review recommended
 *   0.6–1.0  → High risk (red) — manual review required before activation
 */

interface Props {
  score: number;
  flags: string[];
}

export function FraudScoreIndicator({ score, flags }: Props) {
  const pct = Math.round(score * 100);

  const { label, bg, text, bar } =
    score < 0.3
      ? { label: 'Low Risk', bg: 'bg-green-50', text: 'text-green-800', bar: 'bg-green-500' }
      : score < 0.6
      ? { label: 'Medium Risk — Review Recommended', bg: 'bg-amber-50', text: 'text-amber-800', bar: 'bg-amber-500' }
      : { label: 'High Risk — Manual Review Required', bg: 'bg-red-50', text: 'text-red-800', bar: 'bg-red-500' };

  return (
    <div className={`rounded-lg border p-4 ${bg}`}>
      <div className="flex items-center justify-between mb-2">
        <span className={`text-sm font-semibold ${text}`}>{label}</span>
        <span className={`text-sm font-mono font-bold ${text}`}>{pct}/100</span>
      </div>

      {/* Score bar */}
      <div className="h-2 bg-gray-200 rounded-full overflow-hidden mb-3">
        <div className={`h-full rounded-full ${bar} transition-all`} style={{ width: `${pct}%` }} />
      </div>

      {/* Flags */}
      {flags.length > 0 && (
        <ul className="space-y-1">
          {flags.map((flag, i) => (
            <li key={i} className={`text-xs ${text} flex gap-1`}>
              <span>•</span>
              <span>{flag}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
