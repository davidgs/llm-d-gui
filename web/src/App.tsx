/**
 * Root application shell: React Query, client-side routing, and page routes.
 */
import { BrowserRouter, Navigate, Routes, Route } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Layout } from './components/Layout';
import { ModelsPage } from './pages/ModelsPage';
import { ModelDetailPage } from './pages/ModelDetailPage';
import { DeployPage } from './pages/DeployPage';
import { RoutingPage } from './pages/RoutingPage';
import { BootstrapPage } from './pages/BootstrapPage';
import { ClustersPage } from './pages/ClustersPage';
import { BenchmarksPage } from './pages/BenchmarksPage';
import { PlaygroundPage } from './pages/PlaygroundPage';
import { YAMLStudioPage } from './pages/YAMLStudioPage';
import { TopologyPage } from './pages/TopologyPage';
import { SettingsPage } from './pages/SettingsPage';
import { DocsPage } from './pages/DocsPage';

const queryClient = new QueryClient();

/** Top-level router and shared providers for all GUI pages. */
export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Routes>
          <Route element={<Layout />}>
            <Route path="/" element={<Navigate to="/topology" replace />} />
            <Route path="/topology" element={<TopologyPage />} />
            <Route path="/models" element={<ModelsPage />} />
            <Route path="/models/:name" element={<ModelDetailPage />} />
            <Route path="/deploy" element={<DeployPage />} />
            <Route path="/routing" element={<RoutingPage />} />
            <Route path="/bootstrap" element={<BootstrapPage />} />
            <Route path="/settings" element={<SettingsPage />} />
            <Route path="/clusters" element={<ClustersPage />} />
            <Route path="/benchmarks" element={<BenchmarksPage />} />
            <Route path="/playground" element={<PlaygroundPage />} />
            <Route path="/yaml" element={<YAMLStudioPage />} />
            <Route path="/docs" element={<DocsPage />} />
            <Route path="/docs/*" element={<DocsPage />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  );
}
