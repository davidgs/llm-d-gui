import { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useMutation } from '@tanstack/react-query';
import { api } from '../services/api';

interface Ctx { namespace: string }

export function PlaygroundPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [prompt, setPrompt] = useState('How are you today?');
  const [model, setModel] = useState('Qwen/Qwen3-32B');
  const [response, setResponse] = useState('');

  const test = useMutation({
    mutationFn: () => api.testInference(namespace, {
      model,
      messages: [{ role: 'user', content: prompt }],
    }),
    onSuccess: (data) => setResponse(JSON.stringify(data, null, 2)),
    onError: (err) => setResponse((err as Error).message),
  });

  return (
    <div className="max-w-2xl">
      <h2 className="text-2xl font-bold mb-4">Inference Playground</h2>
      <div className="space-y-4">
        <div>
          <label className="text-sm text-slate-400">Model</label>
          <input className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
            value={model} onChange={(e) => setModel(e.target.value)} />
        </div>
        <div>
          <label className="text-sm text-slate-400">Prompt</label>
          <textarea className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2 h-24"
            value={prompt} onChange={(e) => setPrompt(e.target.value)} />
        </div>
        <button onClick={() => test.mutate()} disabled={test.isPending}
          className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50 text-sm">
          {test.isPending ? 'Sending...' : 'Send Request'}
        </button>
        {response && (
          <pre className="bg-slate-900 border border-slate-800 rounded p-3 text-xs overflow-auto max-h-96">
            {response}
          </pre>
        )}
      </div>
    </div>
  );
}
