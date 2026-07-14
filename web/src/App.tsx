import { BrowserRouter, Routes, Route } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Layout } from './components/Layout';
import { OverviewPage } from './pages/OverviewPage';
import { ModelsPage } from './pages/ModelsPage';
import { ModelDetailPage } from './pages/ModelDetailPage';
import { DeployPage } from './pages/DeployPage';
import { RoutingPage } from './pages/RoutingPage';
import { BootstrapPage } from './pages/BootstrapPage';
import { ClustersPage } from './pages/ClustersPage';
import { BenchmarksPage } from './pages/BenchmarksPage';
import { PlaygroundPage } from './pages/PlaygroundPage';
import { YAMLStudioPage } from './pages/YAMLStudioPage';

const queryClient = new QueryClient();

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Routes>
          <Route element={<Layout />}>
            <Route path="/" element={<OverviewPage />} />
            <Route path="/models" element={<ModelsPage />} />
            <Route path="/models/:name" element={<ModelDetailPage />} />
            <Route path="/deploy" element={<DeployPage />} />
            <Route path="/routing" element={<RoutingPage />} />
            <Route path="/bootstrap" element={<BootstrapPage />} />
            <Route path="/clusters" element={<ClustersPage />} />
            <Route path="/benchmarks" element={<BenchmarksPage />} />
            <Route path="/playground" element={<PlaygroundPage />} />
            <Route path="/yaml" element={<YAMLStudioPage />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  );
}
