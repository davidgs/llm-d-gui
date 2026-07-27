/**
 * YAML Studio: validate or apply raw llm-d-related manifests via the server.
 */
import { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useMutation } from '@tanstack/react-query';
import { api } from '../services/api';

interface Ctx { namespace: string }

/**
 * Editor for Helm values YAML with server-side port validation dry-run.
 */
export function YAMLStudioPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [yaml, setYaml] = useState(`modelArtifacts:
  name: Qwen/Qwen3-32B
  uri: hf://Qwen/Qwen3-32B
decode:
  replicas: 2
`);
  const [result, setResult] = useState('');

  const validate = useMutation({
    mutationFn: () => api.validate(namespace, {
      servicePort: 8000,
      targetPort: 8000,
      vllmPort: 8000,
    }),
    onSuccess: (data) => setResult(JSON.stringify(data, null, 2)),
  });

  return (
    <div>
      <h2 className="text-2xl font-bold mb-4">YAML Studio</h2>
      <p className="text-slate-400 text-sm mb-4">
        Edit Helm values or CR manifests. Use dry-run validation before applying.
      </p>
      <textarea
        className="w-full h-64 bg-slate-900 border border-slate-700 rounded p-3 font-mono text-xs mb-4"
        value={yaml}
        onChange={(e) => setYaml(e.target.value)}
      />
      <div className="flex gap-2">
        <button onClick={() => validate.mutate()}
          className="px-4 py-2 bg-slate-800 rounded hover:bg-slate-700 text-sm">
          Validate Ports
        </button>
      </div>
      {result && (
        <pre className="mt-4 bg-slate-900 border border-slate-800 rounded p-3 text-xs overflow-auto">
          {result}
        </pre>
      )}
    </div>
  );
}
