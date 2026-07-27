/** Props for {@link StatusBadge}. */
export interface StatusBadgeProps {
  /** Status token from the API or workload (e.g. `Ready`, `warning`). */
  status: string;
}

const colors: Record<string, string> = {
  ready: 'bg-green-900 text-green-300',
  degraded: 'bg-yellow-900 text-yellow-300',
  missing: 'bg-red-900 text-red-300',
  warning: 'bg-yellow-900 text-yellow-300',
  not_installed: 'bg-red-900 text-red-300',
  Installing: 'bg-blue-900 text-blue-300',
  Downloading: 'bg-blue-900 text-blue-300',
  Starting: 'bg-yellow-900 text-yellow-300',
  Pending: 'bg-yellow-900 text-yellow-300',
  Ready: 'bg-green-900 text-green-300',
  Degraded: 'bg-yellow-900 text-yellow-300',
  Unavailable: 'bg-amber-900 text-amber-300',
  NotReady: 'bg-amber-900 text-amber-300',
  Failed: 'bg-red-900 text-red-300',
  Error: 'bg-red-900 text-red-300',
  CrashLoopBackOff: 'bg-red-900 text-red-300',
  ImagePullBackOff: 'bg-red-900 text-red-300',
  ErrImagePull: 'bg-red-900 text-red-300',
  OOMKilled: 'bg-red-900 text-red-300',
  CreateContainerConfigError: 'bg-red-900 text-red-300',
};

/**
 * Colored pill label for Kubernetes or health status strings.
 */
export function StatusBadge({ status }: StatusBadgeProps) {
  const cls = colors[status] || 'bg-slate-800 text-slate-300';
  return (
    <span className={`px-2 py-0.5 rounded text-xs font-medium ${cls}`}>
      {status}
    </span>
  );
}
