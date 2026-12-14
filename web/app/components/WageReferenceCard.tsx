/**
 * WageReferenceCard — shows the ILO wage reference range for the
 * selected job category and country, with the entered salary as a marker.
 * Displayed live on the new contract form after salary blur.
 */

interface WageData {
  isAnomalous: boolean;
  percentile: number;
  referenceMinUsdc: number;
  referenceMedianUsdc: number;
  referenceMaxUsdc: number;
  flags: string[];
}

export function WageReferenceCard({ data }: { data: WageData }) {
  return (
    <div className={`rounded-lg border p-4 ${data.isAnomalous ? 'bg-red-50 border-red-200' : 'bg-blue-50 border-blue-200'}`}>
      <p className={`text-sm font-semibold mb-2 ${data.isAnomalous ? 'text-red-800' : 'text-blue-800'}`}>
        {data.isAnomalous
          ? '⚠ Salary is below the reference minimum for this role'
          : `Salary is at the ${Math.round(data.percentile)}th percentile for this role`}
      </p>
      <div className="grid grid-cols-3 gap-2 text-xs text-center">
        <div className="rounded bg-white p-2 border">
          <div className="text-gray-500 mb-0.5">Reference Min</div>
          <div className="font-semibold text-gray-800">${data.referenceMinUsdc}/mo</div>
        </div>
        <div className="rounded bg-white p-2 border">
          <div className="text-gray-500 mb-0.5">Median</div>
          <div className="font-semibold text-gray-800">${data.referenceMedianUsdc}/mo</div>
        </div>
        <div className="rounded bg-white p-2 border">
          <div className="text-gray-500 mb-0.5">Reference Max</div>
          <div className="font-semibold text-gray-800">${data.referenceMaxUsdc}/mo</div>
        </div>
      </div>
      {data.flags.map((f, i) => (
        <p key={i} className="text-xs text-red-700 mt-2">• {f}</p>
      ))}
    </div>
  );
}
