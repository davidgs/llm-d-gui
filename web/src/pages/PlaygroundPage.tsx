/**
 * Chat / completions playground against the discovered or configured inference gateway.
 */
import { useEffect, useMemo, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useMutation, useQuery } from '@tanstack/react-query';
import { api } from '../services/api';

interface Ctx { namespace: string }

interface ChatCompletion {
  id?: string;
  model?: string;
  choices?: {
    message?: { role?: string; content?: string };
    finish_reason?: string;
  }[];
  usage?: {
    prompt_tokens?: number;
    completion_tokens?: number;
    total_tokens?: number;
  };
  error?: string;
}

interface Exchange {
  prompt: string;
  model: string;
  raw: ChatCompletion | { error: string };
  error?: string;
}

function splitAssistantContent(content: string): { thinking?: string; reply: string } {
  const match = content.match(/<think>([\s\S]*?)<\/think>\s*([\s\S]*)/i);
  if (match) {
    return { thinking: match[1].trim(), reply: match[2].trim() || '(empty reply)' };
  }
  return { reply: content.trim() };
}

/**
 * OpenAI-compatible chat completion playground against the cluster gateway.
 *
 * Discovers models from the router when possible and renders assistant replies with optional reasoning.
 */
export function PlaygroundPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [prompt, setPrompt] = useState('How are you today?');
  const [model, setModel] = useState('');
  const [exchange, setExchange] = useState<Exchange | null>(null);
  const [showThinking, setShowThinking] = useState(false);
  const [showRaw, setShowRaw] = useState(false);

  const config = useQuery({
    queryKey: ['config'],
    queryFn: () => api.getConfig(),
  });

  const inferenceModels = useQuery({
    queryKey: ['inference-models', namespace],
    queryFn: () => api.listInferenceModels(namespace),
    retry: 1,
  });

  const modelIds = (inferenceModels.data?.data || []).map((m) => m.id);

  useEffect(() => {
    if (!model && modelIds.length > 0) {
      setModel(modelIds[0]);
    }
  }, [model, modelIds]);

  const test = useMutation({
    mutationFn: () =>
      api.testInference(namespace, {
        model,
        messages: [{ role: 'user', content: prompt }],
        max_tokens: 256,
      }) as Promise<ChatCompletion>,
    onSuccess: (data) => {
      setShowThinking(false);
      setShowRaw(false);
      setExchange({ prompt, model, raw: data });
    },
    onError: (err) => {
      setShowRaw(false);
      setExchange({
        prompt,
        model,
        raw: { error: (err as Error).message },
        error: (err as Error).message,
      });
    },
  });

  const parsed = useMemo(() => {
    if (!exchange || exchange.error) return null;
    const content = exchange.raw && 'choices' in exchange.raw
      ? exchange.raw.choices?.[0]?.message?.content
      : undefined;
    if (!content) return { reply: '(no assistant content in response)', thinking: undefined as string | undefined };
    return splitAssistantContent(content);
  }, [exchange]);

  const endpoint = config.data?.gatewayEndpoint;
  const usage = exchange && !exchange.error && 'usage' in exchange.raw ? exchange.raw.usage : undefined;

  return (
    <div className="max-w-2xl">
      <h2 className="text-2xl font-bold mb-4">Inference Playground</h2>
      <p className="text-sm text-slate-400 mb-4">
        Sends OpenAI-compatible chat completions through the cluster router
        {endpoint ? (
          <>
            {' '}(<code className="text-slate-300">{endpoint}</code>)
          </>
        ) : (
          <> (auto-discovering endpoint…)</>
        )}
      </p>
      <div className="space-y-4">
        <div>
          <label className="text-sm text-slate-400">Model</label>
          {modelIds.length > 0 ? (
            <select
              className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
              value={model}
              onChange={(e) => setModel(e.target.value)}
            >
              {modelIds.map((id) => (
                <option key={id} value={id}>{id}</option>
              ))}
            </select>
          ) : (
            <input
              className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
              value={model}
              onChange={(e) => setModel(e.target.value)}
              placeholder="Qwen/Qwen3-0.6B"
            />
          )}
          {inferenceModels.isError && (
            <p className="text-xs text-amber-400 mt-1">
              Could not list models from router — enter the model id manually.
            </p>
          )}
        </div>
        <div>
          <label className="text-sm text-slate-400">Prompt</label>
          <textarea
            className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2 h-24"
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
          />
        </div>
        <button
          onClick={() => test.mutate()}
          disabled={test.isPending || !model}
          className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50 text-sm"
        >
          {test.isPending ? 'Sending…' : 'Send Request'}
        </button>

        {exchange && (
          <div className="space-y-3">
            <div className="rounded-lg border border-slate-800 bg-slate-900 overflow-hidden">
              <div className="px-3 py-2 border-b border-slate-800 text-xs text-slate-500">You</div>
              <div className="px-3 py-3 text-sm text-slate-200 whitespace-pre-wrap">{exchange.prompt}</div>
            </div>

            <div className="rounded-lg border border-slate-800 bg-slate-900 overflow-hidden">
              <div className="px-3 py-2 border-b border-slate-800 flex items-center justify-between gap-2">
                <span className="text-xs text-slate-500">Assistant</span>
                {usage && (
                  <span className="text-xs text-slate-600">
                    {usage.completion_tokens ?? '?'} tokens
                    {exchange.raw && 'model' in exchange.raw && exchange.raw.model
                      ? ` · ${exchange.raw.model}`
                      : ''}
                  </span>
                )}
              </div>

              {exchange.error ? (
                <div className="px-3 py-3 text-sm text-red-400">{exchange.error}</div>
              ) : (
                <div className="px-3 py-3 space-y-3">
                  {parsed?.thinking && (
                    <div>
                      <button
                        type="button"
                        className="text-xs text-slate-400 hover:text-slate-200"
                        onClick={() => setShowThinking((v) => !v)}
                      >
                        {showThinking ? 'Hide reasoning ▴' : 'Show reasoning ▾'}
                      </button>
                      {showThinking && (
                        <div className="mt-2 rounded border border-slate-800 bg-slate-950 px-3 py-2 text-xs text-slate-400 whitespace-pre-wrap">
                          {parsed.thinking}
                        </div>
                      )}
                    </div>
                  )}
                  <div className="text-sm text-slate-100 whitespace-pre-wrap leading-relaxed">
                    {parsed?.reply}
                  </div>
                </div>
              )}
            </div>

            <div>
              <button
                type="button"
                className="text-xs text-slate-400 hover:text-slate-200"
                onClick={() => setShowRaw((v) => !v)}
              >
                {showRaw ? 'Hide full exchange ▴' : 'Show full exchange ▾'}
              </button>
              {showRaw && (
                <pre className="mt-2 bg-slate-950 border border-slate-800 rounded p-3 text-xs overflow-auto max-h-96 text-slate-400">
                  {JSON.stringify(exchange.raw, null, 2)}
                </pre>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
