import { useQuery } from '@tanstack/react-query';
import { Link, useSearchParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { useProjectId } from '@/hooks/useProjectId';
import { getPlanningMaterials } from '@/services/api/planningMaterials';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';

export function PlanningMaterialsPage() {
  const projectId = useProjectId();
  const [params, setParams] = useSearchParams();
  const rawIds = params.get('paper_ids');
  const paperIds = rawIds === null ? undefined : rawIds.split(',').filter(Boolean);
  const rawOffset = Number(params.get('offset') ?? 0);
  const offset = Number.isSafeInteger(rawOffset) && rawOffset >= 0 ? rawOffset : 0;
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: qk.planningMaterials(projectId, paperIds, offset),
    queryFn: () => getPlanningMaterials(projectId, { paperIds, offset }),
  });
  const move = (nextOffset: number) => {
    const next = new URLSearchParams(params);
    next.set('offset', String(nextOffset)); setParams(next);
  };
  if (isLoading) return <p className="py-8 text-[13px] text-[var(--muted)]">正在读取本课题文献资料…</p>;
  if (error) {
    const action = classifyApiError(error);
    return <ErrorState message={action.message} onRetry={() => void refetch()} />;
  }
  return <div className="space-y-4">
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--line)] bg-white p-4">
      <div><h2 className="text-[15px] font-bold">科研规划文献资料</h2>
        <p className="mt-1 text-[12px] text-[var(--muted)]">共 {data?.total ?? 0} 篇已解析文献，附原文页码和来源版本，可作为选题与阶段规划的参考。</p>
      </div>
      <div className="flex gap-3 text-[12px] text-[var(--primary-navy)]">
        <button type="button" disabled={isFetching} onClick={() => void refetch()}>刷新资料</button>
        <Link to={`/student/${projectId}/literature`}>返回文献库</Link>
        {paperIds && <Link to={`/student/${projectId}/planning/materials`}>查看全部文献</Link>}
      </div>
    </div>
    {!data?.materials.length ? <EmptyState title="暂无可用文献资料" description="请先在文献库导入 PDF，等待解析完成后刷新。演示样例不参与科研规划资料。" /> : data.materials.map(({ paper, pages }) =>
      <article key={paper.id} className="rounded-xl border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
        <div className="flex items-start justify-between gap-3">
          <div><h3 className="text-[15px] font-bold text-[var(--navy-dark)]">{paper.code} · {paper.title}</h3>
            <p className="mt-1 text-[12px] text-[var(--muted)]">{[paper.authors, paper.venue, paper.year].filter(Boolean).join(' · ') || '未填写作者与来源'} · 来源版本 v{paper.index_version}</p>
          </div>
          <Link className="shrink-0 text-[12px] text-[var(--primary-navy)]" to={`/student/${projectId}/literature/reader/${paper.id}?page=1`}>阅读原文</Link>
        </div>
        <dl className="my-4 grid grid-cols-2 gap-3 text-[12px]">
          {([['研究重点', paper.focus], ['数据集', paper.dataset_info], ['算力条件', paper.compute_info], ['局限性', paper.limitation]] as const).map(([label, value]) =>
            <div key={label} className="rounded-lg bg-[var(--surface-subtle)] p-3"><dt className="mb-1 font-semibold">{label}</dt><dd className="text-[var(--ink-secondary)]">{value || '暂无提取结果'}</dd></div>)}
        </dl>
        <div className="space-y-2">{pages.map((page) => <details key={page.page_no} className="rounded-lg border border-[var(--line)] p-3" open={page.page_no === pages[0]?.page_no}>
          <summary className="cursor-pointer text-[12px] font-semibold">原文摘录 · 第 {page.page_no} 页{page.truncated ? '（节选）' : ''}</summary>
          <p className="mt-2 whitespace-pre-wrap break-words text-[12.5px] leading-relaxed">{page.excerpt}</p>
          <Link className="mt-2 inline-block text-[12px] text-[var(--primary-navy)]" to={`/student/${projectId}/literature/reader/${paper.id}?page=${page.page_no}`}>定位到此页</Link>
        </details>)}</div>
      </article>)}
    {!!data?.total && <div className="flex justify-end gap-4 text-[12px]">
      <button type="button" disabled={offset === 0 || isFetching} onClick={() => move(Math.max(0, offset - data.limit))}>上一批</button>
      <span>{offset + 1}–{Math.min(offset + data.materials.length, data.total)} / {data.total}</span>
      <button type="button" disabled={offset + data.limit >= data.total || isFetching} onClick={() => move(offset + data.limit)}>下一批</button>
    </div>}
  </div>;
}
