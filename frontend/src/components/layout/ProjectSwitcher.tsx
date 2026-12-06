import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, Trash2 } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { createProject, deleteProject, listProjects } from '@/services/api/projects';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function ProjectSwitcher({ projectId }: { projectId: string }) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [createOpen, setCreateOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [newName, setNewName] = useState('');
  const [newField, setNewField] = useState('');
  const [newQuestion, setNewQuestion] = useState('');

  const { data: projects = [] } = useQuery({
    queryKey: qk.projects(),
    queryFn: listProjects,
  });

  const current = projects.find((p) => p.id === projectId);

  const createMut = useMutation({
    mutationFn: () =>
      createProject({
        name: newName.trim(),
        field: newField.trim(),
        gpu_spec: '',
        career_goal: '',
        research_question: newQuestion.trim(),
      }),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: qk.projects() });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      setCreateOpen(false);
      setNewName('');
      setNewField('');
      setNewQuestion('');
      pushToast(`已新增课题「${created.name}」，导师端将同步更新`, 'success');
      navigate(`/student/${created.id}/workspace`);
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '新建课题失败', 'error');
    },
  });

  const deleteMut = useMutation({
    mutationFn: () => deleteProject(projectId),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: qk.projects() });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      setDeleteOpen(false);
      pushToast(`已删除课题「${res.deleted_project_name}」，导师端已同步减少`, 'default');
      if (res.next_project_id) {
        navigate(`/student/${res.next_project_id}/workspace`);
      } else {
        navigate('/student');
      }
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '删除课题失败', 'error');
    },
  });

  const handleCreateSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!newName.trim()) return;
    createMut.mutate();
  };

  return (
    <div className="mx-1 mt-3 mb-1 rounded-[8px] border border-white/10 bg-white/[0.06] p-2.5">
      <div className="mb-1.5 flex items-center justify-between text-[11px] text-[#8fa6bf]">
        <span>当前课题</span>
        <span>{current?.code || projectId}</span>
      </div>
      <select
        aria-label="切换课题"
        value={current?.id ?? ''}
        onChange={(e) => {
          const nextId = e.target.value;
          const nextProj = projects.find((p) => p.id === nextId);
          pushToast(`已切换课题空间：${nextProj?.code || nextId}`);
          navigate(`/student/${nextId}/workspace`);
        }}
        className="w-full rounded-[6px] border border-white/15 bg-[#091424]/60 px-2 py-1.5 text-[12px] font-semibold text-white outline-none focus:border-[#56b4d3]"
      >
        {!current && <option disabled value="">选择课题</option>}
        {projects.map((pr) => (
          <option key={pr.id} value={pr.id} className="bg-[#0f243c] text-white">
            {pr.name}
          </option>
        ))}
      </select>

      <div className="mt-2 flex items-center gap-1.5">
        <button
          type="button"
          onClick={() => setCreateOpen(true)}
          className="inline-flex flex-1 items-center justify-center gap-1 rounded-[5px] border border-white/15 bg-white/[0.08] px-2 py-1 text-[11px] font-medium text-[#d8e6f5] hover:bg-white/[0.15]"
        >
          <Plus className="h-3 w-3" />
          新建课题
        </button>
        {current && (
          <button
            type="button"
            aria-label="删除当前课题"
            onClick={() => setDeleteOpen(true)}
            className="inline-flex items-center justify-center gap-1 rounded-[5px] border border-white/15 bg-white/[0.05] px-2 py-1 text-[11px] font-medium text-[#f3b6b6] hover:bg-[#9e3734]/40 hover:text-white"
          >
            <Trash2 className="h-3 w-3" />
            删除
          </button>
        )}
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent
          title="新建学生课题空间"
          description="创建后会自动绑定到指导教师，导师端对应学生界面将实时同步显示新课题"
        >
          <form onSubmit={handleCreateSubmit} className="space-y-3 text-[12.5px]">
            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">课题名称</span>
              <input
                required
                aria-label="新课题名称"
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder="例如：面向长文本推理的低显存检索增强研究"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </label>
            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">研究领域</span>
              <input
                aria-label="新课题研究领域"
                value={newField}
                onChange={(e) => setNewField(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </label>
            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                初步研究问题（选填）
              </span>
              <input
                aria-label="新课题研究问题"
                value={newQuestion}
                onChange={(e) => setNewQuestion(e.target.value)}
                placeholder="可先留空，进入科研规划后再生成或选定"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </label>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={createMut.isPending || !newName.trim()}
                className="rounded-[6px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                {createMut.isPending ? '创建中…' : '确认创建'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <DialogContent
          title="确认删除当前课题"
          description="删除后将清空该课题的规划、排期、文献与实验记录，导师端也会实时同步移除该课题"
        >
          <div className="space-y-3 text-[12.5px]">
            <p className="rounded-[8px] border border-[#f2b8bc] bg-[#fff7f7] p-3 text-[var(--crimson)]">
              即将删除课题：<strong>{current?.name || projectId}</strong>
            </p>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setDeleteOpen(false)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="button"
                disabled={deleteMut.isPending}
                onClick={() => deleteMut.mutate()}
                className="rounded-[6px] bg-[var(--crimson)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#9e312e] disabled:opacity-50"
              >
                {deleteMut.isPending ? '删除中…' : '确认删除课题'}
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
