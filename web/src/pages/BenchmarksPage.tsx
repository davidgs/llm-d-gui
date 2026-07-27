/**
 * Launch and inspect llm-d-benchmark Jobs in the selected namespace.
 */
import { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { api } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';

interface Ctx { namespace: string }

/**
 * Start benchmark jobs against a model URL and list run status with latency metrics.
 */
export function BenchmarksPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [scenario, setScenario] = useState('optimized-baseline');
  const [modelUrl, setModelUrl] = useState('');

  const { data: runs, refetch } = useQuery({
    queryKey: ['benchmarks', namespace],
    queryFn: () => api.listBenchmarks(namespace),
    refetchInterval: 5000,
  });

  const start = useMutation({
    mutationFn: () => api.startBenchmark(namespace, {
      name: `bench-${Date.now()}`,
      scenario,
      modelUrl,
      duration: '60s',
    }),
    onSuccess: () => refetch(),
  });

  return (
    <div>
      <h2 className="text-2xl font-bold mb-4">Benchmark Runner</h2>
      <div className="max-w-lg space-y-3 mb-8">
        <div>
          <label className="text-sm text-slate-400">Scenario</label>
          <input className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
            value={scenario} onChange={(e) => setScenario(e.target.value)} />
        </div>
        <div>
          <label className="text-sm text-slate-400">Model URL</label>
          <input className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
            value={modelUrl} onChange={(e) => setModelUrl(e.target.value)} placeholder="http://gateway/v1" />
        </div>
        <button onClick={() => start.mutate()} disabled={start.isPending || !modelUrl}
          className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50 text-sm">
          Start Benchmark
        </button>
      </div>

      <h3 className="font-semibold mb-2">Runs</h3>
      {(runs as { id: string; name: string; status: string; results?: Record<string, number> }[])?.map((r) => (
        <div key={r.id} className="bg-slate-900 border border-slate-800 rounded p-3 mb-2">
          <div className="flex justify-between">
            <span>{r.name}</span>
            <StatusBadge status={r.status} />
          </div>
          {r.results && (
            <div className="text-xs text-slate-400 mt-2">
              TTFT: {r.results.ttft}s · TPOT: {r.results.tpot}s · Throughput: {r.results.throughput} req/s
            </div>
          )}
        </div>
      )) || <p className="text-slate-400 text-sm">No benchmark runs yet.</p>}
    </div>
  );
}
