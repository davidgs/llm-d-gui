/**
 * Day-2 Settings: Hugging Face token Secret and live-applied Prometheus/Grafana URLs.
 */
import { useEffect, useState } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../services/api';

interface Ctx { namespace: string }

/**
 * Day-2 settings for the active namespace: Hugging Face token secret and observability URLs.
 *
 * Changes apply live to the GUI process and persist via the settings API.
 */
export function SettingsPage() {
  const { namespace } = useOutletContext<Ctx>();
  const qc = useQueryClient();

  const { data: settings, isLoading } = useQuery({
    queryKey: ['settings', namespace],
    queryFn: () => api.getSettings(namespace),
  });

  const [hfToken, setHfToken] = useState('');
  const [secretName, setSecretName] = useState('llm-d-hf-token');
  const [prometheusUrl, setPrometheusUrl] = useState('');
  const [grafanaBaseUrl, setGrafanaBaseUrl] = useState('');
  const [grafanaUser, setGrafanaUser] = useState('admin');
  const [grafanaPassword, setGrafanaPassword] = useState('');

  useEffect(() => {
    if (!settings) return;
    setPrometheusUrl(settings.prometheusUrl || '');
    setGrafanaBaseUrl(settings.grafanaBaseUrl || '');
    setGrafanaUser(settings.grafanaUser || 'admin');
    if (settings.hfTokenSecretName) setSecretName(settings.hfTokenSecretName);
  }, [settings]);

  const saveHF = useMutation({
    mutationFn: () => api.putHFToken(namespace, { token: hfToken, secretName }),
    onSuccess: () => {
      setHfToken('');
      void qc.invalidateQueries({ queryKey: ['settings', namespace] });
      void qc.invalidateQueries({ queryKey: ['health', namespace] });
    },
  });

  const discover = useMutation({
    mutationFn: () => api.discoverObservability(settings?.monitoringNamespace),
    onSuccess: (res) => {
      if (res.found) {
        if (res.prometheusUrl) setPrometheusUrl(res.prometheusUrl);
        if (res.grafanaBaseUrl) setGrafanaBaseUrl(res.grafanaBaseUrl);
        if (res.grafanaUser) setGrafanaUser(res.grafanaUser);
      }
    },
  });

  const saveObs = useMutation({
    mutationFn: () =>
      api.putObservabilitySettings({
        prometheusUrl,
        grafanaBaseUrl,
        grafanaUser,
        grafanaPassword: grafanaPassword || undefined,
      }),
    onSuccess: () => {
      setGrafanaPassword('');
      void qc.invalidateQueries({ queryKey: ['settings', namespace] });
      void qc.invalidateQueries({ queryKey: ['config'] });
      void qc.invalidateQueries({ queryKey: ['metrics', namespace] });
    },
  });

  return (
    <div className="max-w-2xl space-y-8">
      <div>
        <h2 className="text-2xl font-bold mb-2">Settings</h2>
        <p className="text-sm text-slate-400">
          Day-2 configuration for namespace <code className="text-slate-300">{namespace}</code>.
          Changes apply immediately without restarting the GUI.
        </p>
      </div>

      {isLoading && <p className="text-sm text-slate-500">Loading…</p>}

      <section className="bg-slate-900 border border-slate-800 rounded p-4 space-y-3">
        <h3 className="font-semibold">Hugging Face token</h3>
        <p className="text-xs text-slate-500">
          Stored as a Kubernetes Secret (never shown again after save). Used for gated models and
          model-server downloads.
        </p>
        <div className="text-sm">
          Status:{' '}
          {settings?.hfTokenPresent ? (
            <span className="text-emerald-400">
              Present ({settings.hfTokenSecretName || 'secret'})
            </span>
          ) : (
            <span className="text-amber-400">Missing</span>
          )}
        </div>
        <div>
          <label className="text-sm text-slate-400">Secret name</label>
          <input
            className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
            value={secretName}
            onChange={(e) => setSecretName(e.target.value)}
          />
        </div>
        <div>
          <label className="text-sm text-slate-400">Token</label>
          <input
            type="password"
            autoComplete="off"
            className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
            value={hfToken}
            onChange={(e) => setHfToken(e.target.value)}
            placeholder="hf_…"
          />
        </div>
        {saveHF.error && (
          <p className="text-red-400 text-sm">{(saveHF.error as Error).message}</p>
        )}
        {saveHF.isSuccess && <p className="text-emerald-400 text-sm">Secret updated.</p>}
        <button
          type="button"
          disabled={saveHF.isPending || !hfToken.trim()}
          onClick={() => saveHF.mutate()}
          className="px-3 py-1.5 bg-blue-600 rounded text-sm hover:bg-blue-500 disabled:opacity-50"
        >
          {saveHF.isPending ? 'Saving…' : 'Save HF token'}
        </button>
      </section>

      <section className="bg-slate-900 border border-slate-800 rounded p-4 space-y-3">
        <h3 className="font-semibold">Observability (Prometheus / Grafana)</h3>
        <p className="text-xs text-slate-500">
          Live-applies to this process and persists to ConfigMap{' '}
          <code className="text-slate-400">llm-d-gui-observability</code> in{' '}
          <code className="text-slate-400">{settings?.guiNamespace || 'llm-d-gui'}</code>.
          Grafana password is only used for dashboard UID discovery via the Grafana API.
        </p>
        <div className="flex gap-2">
          <button
            type="button"
            onClick={() => discover.mutate()}
            disabled={discover.isPending}
            className="px-3 py-1.5 border border-slate-600 rounded text-sm hover:bg-slate-800 disabled:opacity-50"
          >
            {discover.isPending ? 'Discovering…' : 'Discover from cluster'}
          </button>
          {discover.data && !discover.data.found && (
            <span className="text-xs text-amber-400 self-center">
              {discover.data.message || 'Nothing found'}
            </span>
          )}
          {discover.data?.found && (
            <span className="text-xs text-emerald-400 self-center">
              Suggested URLs filled — review and Save
            </span>
          )}
        </div>
        <div>
          <label className="text-sm text-slate-400">Prometheus URL</label>
          <input
            className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
            value={prometheusUrl}
            onChange={(e) => setPrometheusUrl(e.target.value)}
            placeholder="http://10.43.x.x:9090"
          />
        </div>
        <div>
          <label className="text-sm text-slate-400">Grafana base URL</label>
          <input
            className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
            value={grafanaBaseUrl}
            onChange={(e) => setGrafanaBaseUrl(e.target.value)}
            placeholder="http://llm-d-host.local:30776"
          />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className="text-sm text-slate-400">Grafana user</label>
            <input
              className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm"
              value={grafanaUser}
              onChange={(e) => setGrafanaUser(e.target.value)}
            />
          </div>
          <div>
            <label className="text-sm text-slate-400">
              Grafana password{settings?.grafanaPasswordSet ? ' (leave blank to keep)' : ''}
            </label>
            <input
              type="password"
              autoComplete="new-password"
              className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm"
              value={grafanaPassword}
              onChange={(e) => setGrafanaPassword(e.target.value)}
              placeholder={settings?.grafanaPasswordSet ? '••••••••' : 'optional'}
            />
          </div>
        </div>
        {saveObs.error && (
          <p className="text-red-400 text-sm">{(saveObs.error as Error).message}</p>
        )}
        {saveObs.isSuccess && (
          <p className="text-emerald-400 text-sm">
            Applied live.
            {saveObs.data?.warning ? ` (${saveObs.data.warning})` : ''}
          </p>
        )}
        <button
          type="button"
          disabled={saveObs.isPending}
          onClick={() => saveObs.mutate()}
          className="px-3 py-1.5 bg-blue-600 rounded text-sm hover:bg-blue-500 disabled:opacity-50"
        >
          {saveObs.isPending ? 'Saving…' : 'Save observability'}
        </button>
      </section>

      <p className="text-xs text-slate-500">
        Prefer installing observability via{' '}
        <Link className="text-blue-400 underline" to={`/bootstrap?ns=${namespace}`}>
          Bootstrap
        </Link>
        , then use this page to wire or fix URLs.
      </p>
    </div>
  );
}
