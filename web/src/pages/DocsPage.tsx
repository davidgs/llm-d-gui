/**
 * In-app documentation browser: guides, HTTP API, and Go package reference.
 */
import { useMemo } from 'react';
import { Link, useNavigate, useOutletContext, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { api } from '../services/api';

interface Ctx { namespace: string }

/**
 * Docs page with a secondary TOC and Markdown / YAML body loaded from the API.
 */
export function DocsPage() {
  const { namespace } = useOutletContext<Ctx>();
  const navigate = useNavigate();
  const params = useParams();
  const splat = params['*'] || '';

  const { data: catalog, isLoading: catalogLoading } = useQuery({
    queryKey: ['docs'],
    queryFn: api.listDocs,
  });

  const selectedPath = useMemo(() => {
    if (splat) return splat.replace(/^\/+/, '');
    return catalog?.defaultPath || 'deploy-enterprise.md';
  }, [splat, catalog?.defaultPath]);

  const { data: doc, isLoading: docLoading, error } = useQuery({
    queryKey: ['doc', selectedPath],
    queryFn: () => api.getDoc(selectedPath),
    enabled: !!selectedPath,
  });

  const sections = useMemo(() => {
    const map = new Map<string, { path: string; title: string }[]>();
    for (const d of catalog?.docs || []) {
      const list = map.get(d.section) || [];
      list.push({ path: d.path, title: d.title });
      map.set(d.section, list);
    }
    // Prefer Guides, HTTP API, Go packages order
    const order = ['Guides', 'HTTP API', 'Go packages'];
    const keys = [...map.keys()].sort((a, b) => {
      const ai = order.indexOf(a);
      const bi = order.indexOf(b);
      if (ai === -1 && bi === -1) return a.localeCompare(b);
      if (ai === -1) return 1;
      if (bi === -1) return -1;
      return ai - bi;
    });
    return keys.map((section) => ({ section, items: map.get(section)! }));
  }, [catalog?.docs]);

  const openDoc = (path: string) => {
    navigate(`/docs/${path}?ns=${namespace}`);
  };

  const resolveDocHref = (href: string | undefined): string | null => {
    if (!href || href.startsWith('http://') || href.startsWith('https://') || href.startsWith('mailto:')) {
      return null;
    }
    // Strip anchors for navigation target
    const [raw] = href.split('#');
    let target = raw.replace(/^\.\//, '');
    if (target.startsWith('../')) {
      // Resolve relative to current doc directory
      const baseDir = selectedPath.includes('/')
        ? selectedPath.slice(0, selectedPath.lastIndexOf('/') + 1)
        : '';
      const parts = (baseDir + target).split('/');
      const out: string[] = [];
      for (const p of parts) {
        if (p === '' || p === '.') continue;
        if (p === '..') out.pop();
        else out.push(p);
      }
      target = out.join('/');
    } else if (!target.includes('/') && selectedPath.includes('/')) {
      // Same-directory relative link from nested doc
      const baseDir = selectedPath.slice(0, selectedPath.lastIndexOf('/') + 1);
      target = baseDir + target;
    }
    if (target.endsWith('.md') || target.endsWith('.yaml') || target.endsWith('.yml') || target.endsWith('.markdown')) {
      return target;
    }
    // Links like architecture.md without path from root guides
    if (/^[a-z0-9._-]+\.(md|yaml|yml)$/i.test(target)) {
      return target;
    }
    return null;
  };

  return (
    <div className="flex gap-4 min-h-[60vh]">
      <aside className="w-56 shrink-0 border border-slate-800 rounded-lg bg-slate-900/60 p-3 overflow-auto max-h-[calc(100vh-12rem)]">
        <h2 className="text-sm font-semibold text-slate-200 mb-2">Documentation</h2>
        {catalogLoading && <p className="text-xs text-slate-500">Loading…</p>}
        {catalog?.message && (
          <p className="text-xs text-amber-400 mb-2">{catalog.message}</p>
        )}
        {sections.map(({ section, items }) => (
          <div key={section} className="mb-3">
            <div className="text-[10px] uppercase tracking-wide text-slate-500 mb-1">{section}</div>
            <ul className="space-y-0.5">
              {items.map((item) => {
                const active = item.path === selectedPath;
                return (
                  <li key={item.path}>
                    <button
                      type="button"
                      onClick={() => openDoc(item.path)}
                      className={`w-full text-left text-xs px-2 py-1.5 rounded ${
                        active
                          ? 'bg-slate-800 text-blue-300'
                          : 'text-slate-400 hover:bg-slate-800/80 hover:text-slate-200'
                      }`}
                    >
                      {item.title}
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </aside>

      <article className="flex-1 min-w-0 border border-slate-800 rounded-lg bg-slate-900/40 p-5 overflow-auto max-h-[calc(100vh-12rem)]">
        {docLoading && <p className="text-slate-400 text-sm">Loading document…</p>}
        {error && (
          <p className="text-red-400 text-sm">{(error as Error).message}</p>
        )}
        {doc && (
          <>
            <header className="mb-4 pb-3 border-b border-slate-800">
              <div className="text-[10px] uppercase tracking-wide text-slate-500">{doc.section}</div>
              <h1 className="text-xl font-bold text-slate-100 mt-0.5">{doc.title}</h1>
              <code className="text-[11px] text-slate-500">{doc.path}</code>
            </header>
            {doc.contentType.includes('markdown') ? (
              <div className="docs-prose text-sm text-slate-300 leading-relaxed space-y-3">
                <ReactMarkdown
                  remarkPlugins={[remarkGfm]}
                  components={{
                    h1: ({ children }) => <h1 className="text-2xl font-bold text-slate-100 mt-6 mb-2">{children}</h1>,
                    h2: ({ children }) => <h2 className="text-xl font-semibold text-slate-100 mt-5 mb-2">{children}</h2>,
                    h3: ({ children }) => <h3 className="text-lg font-medium text-slate-200 mt-4 mb-1.5">{children}</h3>,
                    p: ({ children }) => <p className="mb-2">{children}</p>,
                    ul: ({ children }) => <ul className="list-disc pl-5 mb-3 space-y-1">{children}</ul>,
                    ol: ({ children }) => <ol className="list-decimal pl-5 mb-3 space-y-1">{children}</ol>,
                    li: ({ children }) => <li>{children}</li>,
                    code: ({ className, children }) => {
                      const block = className?.includes('language-');
                      if (block) {
                        return (
                          <code className="block bg-slate-950 border border-slate-800 rounded p-3 text-xs overflow-x-auto text-slate-300 font-mono whitespace-pre">
                            {children}
                          </code>
                        );
                      }
                      return (
                        <code className="bg-slate-950 border border-slate-800 rounded px-1 py-0.5 text-xs font-mono text-sky-300">
                          {children}
                        </code>
                      );
                    },
                    pre: ({ children }) => <pre className="mb-3 overflow-x-auto">{children}</pre>,
                    table: ({ children }) => (
                      <div className="overflow-x-auto mb-3">
                        <table className="min-w-full text-xs border border-slate-800">{children}</table>
                      </div>
                    ),
                    th: ({ children }) => (
                      <th className="border border-slate-800 bg-slate-950 px-2 py-1.5 text-left text-slate-300">{children}</th>
                    ),
                    td: ({ children }) => (
                      <td className="border border-slate-800 px-2 py-1.5 align-top">{children}</td>
                    ),
                    a: ({ href, children }) => {
                      const docPath = resolveDocHref(href);
                      if (docPath) {
                        return (
                          <Link className="text-blue-400 underline" to={`/docs/${docPath}?ns=${namespace}`}>
                            {children}
                          </Link>
                        );
                      }
                      return (
                        <a
                          className="text-blue-400 underline"
                          href={href}
                          target={href?.startsWith('http') ? '_blank' : undefined}
                          rel={href?.startsWith('http') ? 'noreferrer' : undefined}
                        >
                          {children}
                        </a>
                      );
                    },
                    blockquote: ({ children }) => (
                      <blockquote className="border-l-2 border-slate-600 pl-3 text-slate-400 italic my-3">
                        {children}
                      </blockquote>
                    ),
                    hr: () => <hr className="border-slate-800 my-4" />,
                  }}
                >
                  {doc.content}
                </ReactMarkdown>
              </div>
            ) : (
              <pre className="text-xs font-mono text-slate-300 whitespace-pre-wrap bg-slate-950 border border-slate-800 rounded p-3 overflow-x-auto">
                {doc.content}
              </pre>
            )}
          </>
        )}
      </article>
    </div>
  );
}
