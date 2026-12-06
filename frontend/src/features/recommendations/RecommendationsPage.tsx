import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  BookOpen,
  Bookmark,
  Compass,
  Download,
  ExternalLink,
  Plus,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  Wrench,
  X,
} from 'lucide-react';
import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag, type TagTone } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import {
  favoriteRecommendation,
  listFavorites,
  removeFavorite,
  deleteRecommendation,
  listRecommendations,
  refreshRecommendations,
} from '@/services/api/recommendations';
import { importPlanningPaperToLibrary, inferDirectPdfUrl } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { RecommendationItem, RecommendationSourceDiagnostic } from '@/types/domain';

type ChannelFilter = 'all' | 'frontier' | 'cross_domain' | 'similar' | 'tutorial';

function isSafeExternalUrl(raw?: string): raw is string {
  if (!raw) return false;
  return raw.startsWith('https://') || raw.startsWith('http://');
}

function resolveCardMeta(item: RecommendationItem): {
  label: string;
  tone: TagTone;
  linkLabel: string;
} {
  if (item.rec_type === 'skill' || item.content_kind === 'tutorial') {
    return { label: '技术教学分享', tone: 'amber', linkLabel: '访问教程' };
  }
  if (item.is_cross_domain || item.content_kind === 'cross_domain_paper') {
    return { label: '跨领域同技术借鉴', tone: 'green', linkLabel: '阅读原文' };
  }
  if (item.rec_type === 'frontier') {
    return { label: '前沿论文', tone: 'blue', linkLabel: '阅读原文' };
  }
  return { label: '相似研究', tone: 'teal', linkLabel: '阅读原文' };
}

function matchesChannel(item: RecommendationItem, channel: ChannelFilter): boolean {
  if (channel === 'all') return true;
  if (channel === 'tutorial') return item.rec_type === 'skill' || item.content_kind === 'tutorial';
  if (channel === 'cross_domain') {
    return Boolean(item.is_cross_domain || item.content_kind === 'cross_domain_paper');
  }
  if (channel === 'frontier') return item.rec_type === 'frontier' && !item.is_cross_domain;
  return item.rec_type === 'similar' && !item.is_cross_domain;
}

export function RecommendationsPage({ favoritesOnly = false }: { favoritesOnly?: boolean }) {
  const navigate = useNavigate();
  const projectId = useProjectId();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [channel, setChannel] = useState<ChannelFilter>('all');
  const [searchText, setSearchText] = useState('');
  const [selectedTag, setSelectedTag] = useState<string | null>(null);
  const [expandedSummaries, setExpandedSummaries] = useState<Record<string, boolean>>({});
  const [adoptingId, setAdoptingId] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [importingLibId, setImportingLibId] = useState<string | null>(null);
  const [importedLibIds, setImportedLibIds] = useState<Record<string, boolean>>({});
  const [refreshStatus, setRefreshStatus] = useState<'idle' | 'updated' | 'no_results' | 'search_failed'>('idle');
  const [refreshMessage, setRefreshMessage] = useState<string>('');
  const [sourceDiagnostics, setSourceDiagnostics] = useState<RecommendationSourceDiagnostic[]>([]);

  const {
    data: recs = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: favoritesOnly ? qk.favorites(projectId) : qk.recommendations(projectId),
    queryFn: () => favoritesOnly ? listFavorites(projectId) : listRecommendations(projectId),
  });

  const discoverMut = useMutation({
    mutationFn: async () => {
      await queryClient.cancelQueries({ queryKey: qk.recommendations(projectId) });
      return refreshRecommendations(projectId);
    },
    onSuccess: ({ items, status, count, sources, message }) => {
      setSourceDiagnostics(sources ?? []);
      if (status === 'updated') {
        queryClient.setQueryData(qk.recommendations(projectId), items);
        setRefreshStatus('updated');
        setRefreshMessage('');
        setChannel('all'); setSearchText(''); setSelectedTag(null); setExpandedSummaries({});
        pushToast(`找到 ${count} 条新推荐`, 'success');
      } else if (status === 'no_results') {
        queryClient.setQueryData(qk.recommendations(projectId), items);
        setRefreshStatus('no_results');
        setRefreshMessage('本次在线检索未发现区别于当前列表的新资源。');
        pushToast('没有找到新的推荐', 'warning');
      } else if (status === 'search_failed') {
        if (items.length > 0) {
          queryClient.setQueryData(qk.recommendations(projectId), items);
        }
        setRefreshStatus('search_failed');
        setRefreshMessage(message || '外部学术检索源连接失败或触发频率限制，已保留当前已有推荐与收藏。');
        pushToast('在线检索失败，请稍后重试', 'error');
      } else {
        queryClient.setQueryData(qk.recommendations(projectId), items);
        pushToast('无法确认是否有新的推荐', 'warning');
      }
    },
    onError: (err) => {
      const action = classifyApiError(err);
      const msg = action.kind === 'error_state' ? action.message : '拉取更多真实推荐失败';
      setRefreshStatus('search_failed');
      setRefreshMessage(msg);
      pushToast(msg, 'error');
    },
  });

  const adoptMut = useMutation({
    mutationFn: ({ id }: { id: string }) => {
      setAdoptingId(id);
      return favoriteRecommendation(projectId, id);
    },
    onSuccess: (updated) => {
      queryClient.setQueryData<RecommendationItem[]>(qk.recommendations(projectId), (items) =>
        items?.map((item) => item.id === updated.id ? { ...item, favorited: true } : item),
      );
      void queryClient.invalidateQueries({ queryKey: qk.recommendations(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.favorites(projectId) });
      pushToast(`已收藏「${updated.title}」`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'error_state' ? action.message : '收藏失败，请稍后重试',
        'error',
      );
    },
    onSettled: () => {
      setAdoptingId(null);
    },
  });

  const deleteMut = useMutation({
    mutationFn: ({ id }: { id: string; title: string }) => {
      setDeletingId(id);
      return favoritesOnly ? removeFavorite(projectId, id) : deleteRecommendation(projectId, id);
    },
    onSuccess: (_res, vars) => {
      queryClient.setQueryData<RecommendationItem[]>(
        favoritesOnly ? qk.favorites(projectId) : qk.recommendations(projectId),
        (prev) => (prev ?? []).filter((item) => item.id !== vars.id),
      );
      void queryClient.invalidateQueries({ queryKey: qk.recommendations(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.favorites(projectId) });
      pushToast(`${favoritesOnly ? '已取消收藏' : '已移出推荐'}「${vars.title}」`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'error_state' ? action.message : '删除推荐失败，请稍后重试',
        'error',
      );
    },
    onSettled: () => {
      setDeletingId(null);
    },
  });

  const importToLibraryMut = useMutation({
    mutationFn: (item: RecommendationItem) => {
      setImportingLibId(item.id);
      const yearPart = item.pub_date ? item.pub_date.split('-')[0] : '';
      return importPlanningPaperToLibrary(projectId, {
        title: item.title,
        venue: item.source_venue,
        year: yearPart,
        category: favoritesOnly ? '收藏导入文献' : '推荐拓展文献',
        external_url: item.source_url,
        summary: item.summary || item.reason,
        limitation: item.reason,
      });
    },
    onSuccess: (res, item) => {
      setImportedLibIds((prev) => ({ ...prev, [item.id]: true }));
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(
        res.already_existed
          ? `《${item.title}》已在当前课题文献库中（${res.paper.code}）`
          : res.downloaded_pdf
            ? `已自动下载《${item.title}》PDF 原件并加入文献库（${res.paper.code}）`
            : `已将《${item.title}》加入文献库（${res.paper.code}）；无法直接下载 PDF，已在文献库附上网址供下载后上传`,
        'success',
      );
    },
    onError: (err) => {
      pushToast(classifyApiError(err).message || '加入文献库失败', 'error');
    },
    onSettled: () => {
      setImportingLibId(null);
    },
  });

  const channelCounts = useMemo(() => {
    const counts: Record<ChannelFilter, number> = {
      all: recs.length,
      frontier: 0,
      cross_domain: 0,
      similar: 0,
      tutorial: 0,
    };
    for (const item of recs) {
      if (matchesChannel(item, 'frontier')) counts.frontier++;
      if (matchesChannel(item, 'cross_domain')) counts.cross_domain++;
      if (matchesChannel(item, 'similar')) counts.similar++;
      if (matchesChannel(item, 'tutorial')) counts.tutorial++;
    }
    return counts;
  }, [recs]);

  const filteredRecs = useMemo(() => {
    const kw = searchText.trim().toLowerCase();
    return recs.filter((item) => {
      if (!matchesChannel(item, channel)) return false;
      if (selectedTag) {
        const tagHit = (item.tags ?? []).some(
          (t) => t.toLowerCase() === selectedTag.toLowerCase(),
        );
        if (!tagHit) return false;
      }
      if (!kw) return true;
      const haystack = [
        item.title,
        item.source_venue,
        item.domain_label ?? '',
        item.summary ?? '',
        item.reason,
        ...(item.tags ?? []),
      ]
        .join(' ')
        .toLowerCase();
      return haystack.includes(kw);
    });
  }, [recs, channel, selectedTag, searchText]);

  const hasUnlinkedSeedItems = useMemo(
    () => recs.some((r) => !isSafeExternalUrl(r.source_url)),
    [recs],
  );

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载学术分享与推荐流…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载相关推荐失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const tabs: Array<{ key: ChannelFilter; label: string; icon: typeof BookOpen }> = [
    { key: 'all', label: '全部资源', icon: Sparkles },
    { key: 'frontier', label: '前沿论文', icon: BookOpen },
    { key: 'cross_domain', label: '跨领域同技术借鉴', icon: Compass },
    { key: 'similar', label: '相似研究', icon: BookOpen },
    { key: 'tutorial', label: '技术教学分享', icon: Wrench },
  ];

  return (
    <div>
      {/* 顶部标题与发现栏 */}
      <div className="mb-4 flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            {favoritesOnly ? '我的收藏' : '学术分享与相关推荐'}
          </h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            {favoritesOnly ? '保存喜欢的论文与教程，推荐刷新后仍可在此查看。' : '围绕当前课题发现真实论文与技术教程，点击收藏即可保存至收藏栏。'}
          </p>
        </div>
        <div className="flex items-center gap-2">
        <button type="button" onClick={() => { setChannel('all'); setSearchText(''); setSelectedTag(null); navigate(`/student/${projectId}/${favoritesOnly ? 'recommendations' : 'favorites'}`); }}
          className="inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-2 text-[12.5px]">
          <Bookmark className="h-4 w-4" />{favoritesOnly ? '返回推荐' : '收藏栏'}
        </button>
        {!favoritesOnly && <button
          type="button"
          disabled={discoverMut.isPending}
          onClick={() => discoverMut.mutate()}
          className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-2 text-[12.5px] font-medium text-white hover:bg-[#163a69] disabled:opacity-60"
        >
          <Sparkles className="h-3.5 w-3.5" />
          {discoverMut.isPending ? '正在检索真实文献与教程…' : '发现更多真实资源'}
        </button>}
        </div>
      </div>

      {/* 真实出处保障提示条 */}
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-[10px] border border-[#d6e4f0] bg-[#f4f8fc] px-3.5 py-2 text-[12px] text-[var(--ink-secondary)]">
        <div className="flex items-center gap-2">
          <ShieldCheck className="h-4 w-4 shrink-0 text-[var(--primary-navy)]" />
          <span>
            <strong className="font-semibold text-[var(--navy-dark)]">真实出处保障：</strong>
            所有论文标题、出处、日期与原文/教程链接均严格源自 arXiv / Semantic Scholar / 官方文档，绝不编造。
          </span>
        </div>
        {hasUnlinkedSeedItems && !favoritesOnly && (
          <button
            type="button"
            disabled={discoverMut.isPending}
            onClick={() => discoverMut.mutate()}
            className="text-[12px] font-medium text-[var(--primary-navy)] underline-offset-2 hover:underline"
          >
            点击加载带原文直达链接的真实分享卡片 →
          </button>
        )}
      </div>

      {/* 分享站频道导航 + 站内搜索 */}
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-[11px] border border-[var(--line)] bg-white px-3.5 py-2.5 shadow-[var(--shadow-sm)]">
        <div className="flex flex-wrap items-center gap-1.5" role="tablist" aria-label="推荐频道筛选">
          {tabs.map((tab) => {
            const Icon = tab.icon;
            const active = channel === tab.key;
            return (
              <button
                key={tab.key}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setChannel(tab.key)}
                className={`inline-flex items-center gap-1.5 rounded-[7px] px-2.5 py-1.5 text-[12px] font-medium transition-colors ${
                  active
                    ? 'bg-[var(--primary-navy)] text-white'
                    : 'bg-[#f4f6f9] text-[var(--ink-secondary)] hover:bg-[#e8edf4] hover:text-[var(--navy-dark)]'
                }`}
              >
                <Icon className="h-3.5 w-3.5" />
                <span>{tab.label}</span>
                <span
                  className={`rounded px-1.5 py-0.2 text-[10.5px] ${
                    active ? 'bg-white/20 text-white' : 'bg-white text-[var(--muted)]'
                  }`}
                >
                  {channelCounts[tab.key]}
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex items-center gap-2">
          {selectedTag && (
            <button
              type="button"
              onClick={() => setSelectedTag(null)}
              className="inline-flex items-center gap-1 rounded-full bg-[var(--primary-soft)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--primary-navy)]"
            >
              <span>#{selectedTag}</span>
              <X className="h-3 w-3" />
            </button>
          )}
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--muted)]" />
            <input
              type="search"
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
              placeholder="搜索标题、标签、出处或方法…"
              className="w-[220px] rounded-[7px] border border-[var(--line-strong)] bg-[#fafbfd] py-1.5 pl-8 pr-2.5 text-[12px] outline-none focus:border-[var(--primary-navy)] focus:bg-white"
            />
          </div>
        </div>
      </div>

      {!favoritesOnly && refreshStatus === 'search_failed' && (
        <div
          role="alert"
          className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-[10px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]"
        >
          <div className="flex items-start gap-2">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <div>
              <div className="font-semibold">在线学术检索失败</div>
              <div className="mt-0.5 text-[12px]">
                {refreshMessage || '外部检索源（arXiv / OpenAlex / Semantic Scholar / GitHub）当前不可用，已保留已有推荐与收藏。'}
              </div>
              {sourceDiagnostics.length > 0 && (
                <div className="mt-1 flex flex-wrap gap-2 text-[11px]">
                  {sourceDiagnostics.map((d) => (
                    <span key={d.source} className="rounded bg-white/80 px-2 py-0.5 font-mono">
                      {d.source}: {d.status} ({d.latency_ms}ms)
                    </span>
                  ))}
                </div>
              )}
            </div>
          </div>
          <button
            type="button"
            disabled={discoverMut.isPending}
            onClick={() => discoverMut.mutate()}
            className="rounded-[6px] border border-[#e3a8a5] bg-white px-3 py-1 text-[12px] font-medium text-[var(--crimson)] hover:bg-[#fff8f8]"
          >
            重试在线检索
          </button>
        </div>
      )}

      {!favoritesOnly &&
        refreshStatus !== 'search_failed' &&
        sourceDiagnostics.some((d) => d.status !== 'ok') &&
        sourceDiagnostics.some((d) => d.status === 'ok') && (
          <div className="mb-4 rounded-[10px] border border-[#f3d19e] bg-[var(--amber-soft)] px-4 py-2.5 text-[12px] text-[var(--amber)]">
            <strong>部分外部检索源受限或超时：</strong>
            已正常展示可用检索源结果（
            {sourceDiagnostics
              .map((d) => `${d.source}:${d.status === 'ok' ? `${d.count}条` : d.status}`)
              .join(' · ')}
            ）。
          </div>
        )}

      {/* 分享流卡片列表 */}
      {filteredRecs.length === 0 ? (
        favoritesOnly ? (
          <EmptyState
            title="暂无符合条件的收藏"
            description="在相关推荐中点击「收藏」，喜欢的论文和教程就会保存在这里。"
          />
        ) : recs.length > 0 ? (
          <EmptyState
            title="当前筛选条件下暂无推荐条目"
            description="当前频道、标签或搜索词未匹配到已有条目，可切换频道或清空搜索词。"
          />
        ) : refreshStatus === 'search_failed' ? (
          <ErrorState
            message={refreshMessage || '外部学术检索源请求失败，未能拉取推荐结果'}
            onRetry={() => discoverMut.mutate()}
          />
        ) : refreshStatus === 'no_results' ? (
          <EmptyState
            title="本次检索未匹配到新的外部学术资源"
            description="可在科研规划中补充更具体的中英文课题关键词后，再次点击「发现更多真实资源」。"
          />
        ) : (
          <EmptyState
            title="当前课题尚未拉取在线推荐"
            description="点击右上角「发现更多真实资源」，即可从 arXiv、OpenAlex、Semantic Scholar 与 GitHub 检索真实论文与教程。"
          />
        )
      ) : (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          {filteredRecs.map((r) => {
            const meta = resolveCardMeta(r);
            const hasLink = isSafeExternalUrl(r.source_url);
            const summaryText = r.summary?.trim() ?? '';
            const isLongSummary = summaryText.length > 120;
            const isExpanded = Boolean(expandedSummaries[r.id]);
            const displaySummary =
              isLongSummary && !isExpanded ? `${summaryText.slice(0, 120)}…` : summaryText;
            const isThisAdopting = adoptingId === r.id && adoptMut.isPending;
            const isThisDeleting = deletingId === r.id && deleteMut.isPending;

            return (
              <article
                key={r.id}
                className="flex flex-col justify-between rounded-[12px] border border-[var(--line)] bg-white px-5 py-4 shadow-[var(--shadow-sm)] transition-shadow hover:shadow-md"
              >
                <div>
                  {/* 卡片头部：频道徽章 + 领域标签 + 真实出处与日期 */}
                  <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <StatusTag tone={meta.tone}>{meta.label}</StatusTag>
                      {r.domain_label && <StatusTag tone="neutral">{r.domain_label}</StatusTag>}
                    </div>
                    <span className="text-[11.5px] font-medium text-[var(--muted)]">
                      {r.source_venue}
                      {r.pub_date ? ` · ${r.pub_date}` : ''}
                    </span>
                  </div>

                  {/* 标题（有真实链接时可直接点击直达） */}
                  <h3 className="text-[15px] font-bold leading-[1.45] text-[var(--navy-dark)]">
                    {hasLink ? (
                      <a
                        href={r.source_url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-baseline gap-1.5 hover:text-[var(--primary-navy)] hover:underline"
                      >
                        <span>{r.title}</span>
                        <ExternalLink className="h-3.5 w-3.5 shrink-0 translate-y-[1px] text-[var(--primary-navy)]" />
                      </a>
                    ) : (
                      r.title
                    )}
                  </h3>

                  {/* 摘要 / 教程总结卡片区 */}
                  {summaryText && (
                    <div className="mt-2.5 rounded-[8px] border border-[#e6ecf2] bg-[#f8fafc] px-3 py-2.5 text-[12px] leading-[1.6] text-[var(--ink-secondary)]">
                      <p>{displaySummary}</p>
                      {isLongSummary && (
                        <button
                          type="button"
                          onClick={() =>
                            setExpandedSummaries((prev) => ({
                              ...prev,
                              [r.id]: !prev[r.id],
                            }))
                          }
                          className="mt-1 text-[11.5px] font-medium text-[var(--primary-navy)] hover:underline"
                        >
                          {isExpanded ? '收起摘要' : '展开完整摘要'}
                        </button>
                      )}
                    </div>
                  )}

                  {/* 推荐理由（课题关联 / 跨领域迁移价值） */}
                  <p className="mt-2.5 text-[12px] leading-[1.55] text-[var(--ink-secondary)]">
                    <span className="font-semibold text-[var(--navy-dark)]">推荐理由：</span>
                    {r.reason}
                  </p>

                  {/* 主题标签云（点击可筛选） */}
                  {r.tags && r.tags.length > 0 && (
                    <div className="mt-3 flex flex-wrap gap-1.5">
                      {r.tags.slice(0, 6).map((tag) => (
                        <button
                          key={tag}
                          type="button"
                          onClick={() =>
                            setSelectedTag((curr) => (curr === tag ? null : tag))
                          }
                          className={`rounded-full border px-2 py-0.5 text-[11px] transition-colors ${
                            selectedTag === tag
                              ? 'border-[var(--primary-navy)] bg-[var(--primary-soft)] font-medium text-[var(--primary-navy)]'
                              : 'border-[var(--line)] bg-[#fafbfd] text-[var(--muted)] hover:border-[#cbd5e1] hover:text-[var(--navy-dark)]'
                          }`}
                        >
                          #{tag}
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                {/* 底部操作栏：原文/教程链接与收藏 */}
                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--line)] pt-3">
                  {hasLink ? (
                    <a
                      href={r.source_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 rounded-[6px] border border-[#cbd9ea] bg-[#f4f8fc] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e7f0fa]"
                    >
                      <span>{meta.linkLabel}</span>
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  ) : (
                    <span className="text-[11.5px] text-[var(--muted)]">
                      内置演示条目
                    </span>
                  )}

                  <div className="flex flex-wrap items-center gap-2">
                    {r.rec_type !== 'skill' && (() => {
                      const directPdf = inferDirectPdfUrl(r.source_url);
                      const isImporting = importingLibId === r.id;
                      const alreadyInLib = Boolean(importedLibIds[r.id]) || Boolean(r.adopted_paper_id);
                      return (
                        <>
                          {directPdf && (
                            <a
                              href={directPdf}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="inline-flex items-center gap-1 rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2.5 py-1 text-[12px] font-medium text-[var(--teal)] hover:bg-[#e6f7f4]"
                            >
                              <Download className="h-3.5 w-3.5" />
                              <span>下载 PDF</span>
                            </a>
                          )}
                          <button
                            type="button"
                            disabled={isImporting || alreadyInLib}
                            onClick={() => importToLibraryMut.mutate(r)}
                            className="inline-flex items-center gap-1 rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd] disabled:opacity-60"
                          >
                            <Plus className="h-3.5 w-3.5" />
                            <span>
                              {alreadyInLib ? '已入文献库' : isImporting ? '加入中…' : '加入文献库'}
                            </span>
                          </button>
                        </>
                      );
                    })()}

                    <button
                      type="button"
                      disabled={isThisAdopting || isThisDeleting}
                      title={favoritesOnly ? '取消收藏这条资源' : '移出当前推荐列表'}
                      onClick={() => deleteMut.mutate({ id: r.id, title: r.title })}
                      className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] text-[var(--muted)] transition-colors hover:border-[#e5b4b4] hover:bg-[#fdf2f2] hover:text-[var(--crimson)] disabled:opacity-50"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      <span>{isThisDeleting ? '处理中…' : favoritesOnly ? '取消收藏' : '移出推荐'}</span>
                    </button>

                    {!favoritesOnly && <button
                      type="button"
                      disabled={r.favorited || isThisAdopting || isThisDeleting}
                      onClick={() => adoptMut.mutate({ id: r.id })}
                      className={`rounded-[6px] border px-3 py-1 text-[12px] font-medium ${
                        r.favorited
                          ? 'border-[var(--line-strong)] bg-white text-[var(--ink)]'
                          : 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white hover:bg-[#163a69] disabled:opacity-60'
                      }`}
                    >
                      {r.favorited ? '已收藏' : isThisAdopting ? '收藏中…' : '收藏'}
                    </button>}
                  </div>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
