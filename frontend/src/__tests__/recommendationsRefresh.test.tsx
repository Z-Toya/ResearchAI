import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RecommendationsPage } from '@/features/recommendations/RecommendationsPage';
import type { RecommendationRefresh } from '@/services/api/recommendations';
import { useUiStore } from '@/stores/useUiStore';
import type { RecommendationItem } from '@/types/domain';

vi.mock('@/hooks/useProjectId', () => ({ useProjectId: () => 'proj-a' }));

const current: RecommendationItem = {
  id: 'existing',
  project_id: 'proj-a',
  title: 'Existing Online Paper',
  rec_type: 'frontier',
  source_venue: 'arXiv',
  pub_date: '2026-12',
  source_url: 'https://arxiv.org/abs/2612.00001',
  reason: 'Matches the project',
  target_task: '',
  adopt_target: 'literature',
  action_label: '加入文献库',
  adopted: false,
};
const fresh: RecommendationItem = { ...current, id: 'new', title: 'New Online Paper' };

function mount(status?: RecommendationRefresh['status']) {
  const items = status === 'updated' ? [fresh] : [current];
  const payload = status ? { items, status, count: status === 'updated' ? 1 : 0 } : items;
  const fetchMock = vi.fn().mockImplementation(async (input: string) => {
    const url = new URL(input, 'http://localhost');
    const data = url.searchParams.has('discover') ? payload : [current];
    return new Response(JSON.stringify({ code: 0, data }), {
      headers: { 'Content-Type': 'application/json' },
    });
  });
  vi.stubGlobal('fetch', fetchMock);

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <RecommendationsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return fetchMock;
}

afterEach(() => {
  cleanup();
  useUiStore.setState({ toasts: [] });
  vi.unstubAllGlobals();
});

describe('recommendation discovery', () => {
  it.each([
    ['updated', '找到 1 条新推荐', 'success'],
    ['no_results', '没有找到新的推荐', 'warning'],
    ['search_failed', '在线检索失败，请稍后重试', 'error'],
    [undefined, '无法确认是否有新的推荐', 'warning'],
  ] as const)('shows a truthful outcome for %s', async (status, message, tone) => {
    const fetch = mount(status);
    expect(await screen.findByText(current.title)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '发现更多真实资源' }));
    await waitFor(() => expect(useUiStore.getState().toasts).toEqual([
      expect.objectContaining({ message, tone }),
    ]));
    expect(fetch).toHaveBeenNthCalledWith(2, expect.stringContaining('?discover=1&refresh_status=1'), expect.anything());
    expect(screen.getByText(status === 'updated' ? fresh.title : current.title)).toBeInTheDocument();
    expect(screen.queryByText(status === 'updated' ? current.title : fresh.title)).not.toBeInTheDocument();
  });
});
