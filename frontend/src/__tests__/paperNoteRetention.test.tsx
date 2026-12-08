import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { setupServer } from 'msw/node';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { NotesPage } from '@/features/notes/NotesPage';
import { authAndProjectHandlers } from '@/mocks/handlers/authAndProjects';
import { literatureAndNotesHandlers } from '@/mocks/handlers/literatureAndNotes';
import { planningAndExecHandlers } from '@/mocks/handlers/planningAndExec';
import { resetMockDb } from '@/mocks/state';
import { createAnnotation } from '@/services/api/annotations';
import { createNote } from '@/services/api/notes';
import { deletePaper } from '@/services/api/papers';

const server = setupServer(...authAndProjectHandlers, ...literatureAndNotesHandlers, ...planningAndExecHandlers);
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => resetMockDb());
afterEach(() => {
  cleanup();
  server.resetHandlers();
});
afterAll(() => server.close());

it('keeps a reading note and annotation excerpts visible without navigating to a deleted original', async () => {
  const projectId = 'proj-a';
  const note = await createNote(projectId, {
    note_type: 'reading', title: '保留的阅读记录', task_ref: '',
    paper_refs: ['论文A', '论文B'], goal: '我的原始研究目标', setup: '',
    observation: '保留正文 [[paper:pA:1|历史内嵌来源]]', next_step: '',
  });
  await createAnnotation(projectId, {
    paper_id: 'pA', page_no: 1, quote: '我的原文摘录',
    comment: '我的独立批注', task_ref: '',
  });
  await deletePaper(projectId, 'pA');

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/student/${projectId}/notes/${note.id}`]}>
        <Routes>
          <Route path="/student/:projectId/notes/:noteId" element={<NotesPage />} />
          <Route path="*" element={<div>Reader navigation</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

  expect(await screen.findByDisplayValue('我的原始研究目标')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: '移除引用 论文B' })).toBeInTheDocument();
  expect(screen.getByText('正文引用：历史内嵌来源 · 原文不可用')).toBeInTheDocument();
  expect(await screen.findByText('我的原文摘录')).toBeInTheDocument();
  fireEvent.click(screen.getByText('我的独立批注'));
  expect(screen.queryByText('Reader navigation')).not.toBeInTheDocument();
});
