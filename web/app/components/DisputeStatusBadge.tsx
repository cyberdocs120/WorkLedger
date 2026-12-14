const STATUS_STYLES: Record<string, string> = {
  Open:                   'bg-yellow-100 text-yellow-800',
  UnderReview:            'bg-blue-100 text-blue-800',
  ResolvedWorkerFavour:   'bg-green-100 text-green-800',
  ResolvedEmployerFavour: 'bg-gray-100 text-gray-700',
  ResolvedSettled:        'bg-teal-100 text-teal-800',
  EscalatedToRegulator:   'bg-purple-100 text-purple-800',
  Withdrawn:              'bg-gray-100 text-gray-500',
};

const STATUS_LABELS: Record<string, string> = {
  Open:                   'Open',
  UnderReview:            'Under Review',
  ResolvedWorkerFavour:   'Resolved — Worker',
  ResolvedEmployerFavour: 'Resolved — Employer',
  ResolvedSettled:        'Settled',
  EscalatedToRegulator:   'Escalated',
  Withdrawn:              'Withdrawn',
};

export function DisputeStatusBadge({ status }: { status: string }) {
  const style = STATUS_STYLES[status] ?? 'bg-gray-100 text-gray-700';
  const label = STATUS_LABELS[status] ?? status;
  return (
    <span className={`inline-flex items-center px-2.5 py-1 rounded-full text-xs font-medium ${style}`}>
      {label}
    </span>
  );
}
