import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent, DialogTrigger } from '@/components/ui/Dialog';
import { createProject, listProjects } from '@/services/api/projects';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function ProjectListRedirect() {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const lastProjectId = useUiStore((s) => s.last_project_id);
  const pushToast = useUiStore((s) => s.pushToast);

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [field, setField] = useState('');
  const [gpuSpec, setGpuSpec] = useState('');
  const [careerGoal, setCareerGoal] = useState('');
  const [question, setQuestion] = useState('');
  const [mentorId, setMentorId] = useState('');

  const forceList = searchParams.get('list') === '1';

  const { data: projects, isLoading, error, refetch } = useQuery({
    queryKey: qk.projects(),
    queryFn: listProjects,
  });

  useEffect(() => {
    const target = projects?.find((p) => p.id === lastProjectId)?.id ?? projects?.[0]?.id;
    if (!forceList && target) {
      const firstLoginPlanning = sessionStorage.getItem('rai_first_login_planning') === '1';
      if (firstLoginPlanning) {
        sessionStorage.removeItem('rai_first_login_planning');
        navigate(`/student/${target}/planning/conditions`, { replace: true });
      } else {
        navigate(`/student/${target}/workspace`, { replace: true });
      }
    }
  }, [forceList, projects, lastProjectId, navigate]);

  const createMut = useMutation({
    mutationFn: createProject,
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: qk.projects() });
      setCreateOpen(false);
      pushToast(`已创建课题空间：${created.name}`, 'success');
      navigate(`/student/${created.id}/workspace`);
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '创建课题失败', 'error');
    },
  });

  const handleCreate = (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    createMut.mutate({
      name: name.trim(),
      field: field.trim(),
      gpu_spec: gpuSpec.trim(),
      career_goal: careerGoal.trim(),
      research_question: question.trim(),
      ...(mentorId ? { mentor_id: mentorId } : {}),
    });
  };

  if (isLoading) {
    return (
      <div className="mx-auto max-w-4xl p-8 text-[13px] text-[var(--muted)]">
        正在加载课题空间列表…
      </div>
    );
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <div className="mx-auto max-w-4xl p-8">
        <ErrorState
          message={action.kind === 'error_state' ? action.message : '加载课题列表失败'}
          traceId={action.kind === 'error_state' ? action.traceId : undefined}
          onRetry={() => void refetch()}
        />
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-[1040px] px-6 py-8">
      <div className="mb-5 flex items-center justify-between">
        <div>
          <h1 className="text-[20px] font-bold text-[var(--navy-dark)]">我的课题空间</h1>
          <p className="mt-0.5 text-[12.5px] text-[var(--muted)]">
            每个课题拥有独立的文献库、研究笔记、实验档案与科研问答上下文
          </p>
        </div>

        <Dialog open={createOpen} onOpenChange={setCreateOpen}>
          <DialogTrigger asChild>
            <button
              type="button"
              className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-2 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
            >
              <Plus className="h-4 w-4" />
              新建课题
            </button>
          </DialogTrigger>
          <DialogContent title="新建科研课题空间" description="创建课题时将同步初始化科研规划配置">
            <form onSubmit={handleCreate} className="space-y-3">
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  课题名称
                </label>
                <input
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
                  placeholder="例如：低资源场景下的检索增强问答研究"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    研究领域
                  </label>
                  <input
                    value={field}
                    onChange={(e) => setField(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    实验算力
                  </label>
                  <input
                    value={gpuSpec}
                    onChange={(e) => setGpuSpec(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
                  />
                </div>
              </div>
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  核心研究问题
                </label>
                <input
                  value={question}
                  onChange={(e) => setQuestion(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
                  placeholder="可选：初步拟定的研究问题"
                />
              </div>
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  个人发展方向
                </label>
                <input
                  value={careerGoal}
                  onChange={(e) => setCareerGoal(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
                />
              </div>
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  指导老师账户 ID（选填，创建后也可随时输入更换）
                </label>
                <input
                  aria-label="新建课题指导老师账户ID"
                  value={mentorId}
                  onChange={(e) => setMentorId(e.target.value)}
                  placeholder="选填：输入指导老师账户 ID 或登录账号，留空沿用默认或暂不绑定"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px]"
                />
              </div>
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setCreateOpen(false)}
                  className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px]"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={createMut.isPending}
                  className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white"
                >
                  {createMut.isPending ? '创建中…' : '确认创建'}
                </button>
              </div>
            </form>
          </DialogContent>
        </Dialog>
      </div>

      {!projects || projects.length === 0 ? (
        <EmptyState title="暂无课题" description="请点击右上角新建您的第一个科研课题空间。" />
      ) : (
        <div className="grid grid-cols-2 gap-4">
          {projects.map((p) => (
            <div
              key={p.id}
              className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]"
            >
              <div className="flex items-center justify-between">
                <StatusTag tone="blue">{p.code}</StatusTag>
                <span className="tabular-nums text-[12px] text-[var(--muted)]">
                  进度 {p.completion_pct}%
                </span>
              </div>
              <h2 className="mt-2.5 text-[15.5px] font-bold text-[var(--navy-dark)]">{p.name}</h2>
              <p className="mt-1 text-[12px] text-[var(--muted)]">
                {p.field} · 导师 {p.mentor_name || '暂未绑定'}
              </p>
              <div className="mt-3 flex items-center justify-between border-t border-[var(--line)] pt-3 text-[12px]">
                <span className="text-[var(--ink-secondary)]">
                  {p.paper_count} 篇文献 · {p.experiment_count} 组实验
                </span>
                <button
                  type="button"
                  onClick={() => navigate(`/student/${p.id}/workspace`)}
                  className="rounded-[6px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white"
                >
                  进入课题空间
                </button>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
