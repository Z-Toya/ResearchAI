import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useAIModelSelection } from '@/hooks/useAIModelSelection';
import { listAIModels } from '@/services/api/ai';
import type { SelectableAIModel } from '@/types/domain';

vi.mock('@/services/api/ai', () => ({ listAIModels: vi.fn() }));

const simulated: SelectableAIModel = {
  id: 'test-sim', label: 'Local simulation', provider: 'local', tier: 'light',
  specialty: 'planning', mode: 'simulated', endpoint: '/api/v1/ai/mock-chat/completions', is_default: true,
};
const live: SelectableAIModel = {
  ...simulated, id: 'test-live', label: 'Live model', mode: 'live', endpoint: '', is_default: false,
};

function renderModelSelection(models: SelectableAIModel[]) {
  vi.mocked(listAIModels).mockResolvedValue(models);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderHook(useAIModelSelection, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

afterEach(() => {
  cleanup();
  vi.unstubAllEnvs();
  vi.clearAllMocks();
});

describe('AI model execution mode', () => {
  it('can require live models locally independently of HTTP transport', async () => {
    vi.stubEnv('VITE_API_MODE', 'mock');
    vi.stubEnv('VITE_AI_REQUIRE_LIVE', 'true');
    const { result } = renderModelSelection([simulated, live]);
    await waitFor(() => expect(result.current.activeModel).toEqual(live));
    expect(result.current.models).toEqual([live]);
  });

  it('does not expose a simulated fallback in production even if allowed by env', async () => {
    vi.stubEnv('MODE', 'production');
    vi.stubEnv('PROD', true);
    vi.stubEnv('VITE_AI_REQUIRE_LIVE', 'false');
    const { result } = renderModelSelection([simulated]);
    await waitFor(() => expect(result.current.modelStatus).toBe('暂无可用模型'));
    expect(result.current.models).toEqual([]);
    expect(result.current.activeModel).toBeUndefined();
  });

  it('retains simulated models in the dedicated local integration build', async () => {
    vi.stubEnv('MODE', 'integration');
    vi.stubEnv('PROD', true);
    vi.stubEnv('VITE_API_MODE', 'real');
    vi.stubEnv('VITE_AI_REQUIRE_LIVE', 'false');
    const { result } = renderModelSelection([simulated]);
    await waitFor(() => expect(result.current.activeModel).toEqual(simulated));
  });
});
