import { useQueryClient } from '@tanstack/react-query';
import { Compass } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { demoSwitch, login } from '@/services/api/auth';
import { setToken } from '@/services/http';
import { useUiStore } from '@/stores/useUiStore';

export function LoginPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const setViewMode = useUiStore((s) => s.setViewMode);

  const [loginName, setLoginName] = useState('student_lin');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const showPresets = import.meta.env.VITE_API_MODE !== 'real' || import.meta.env.VITE_DEMO_QUICK_SWITCH === 'true';

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setLoading(true);
    try {
      const res = await login(loginName, password);
      setToken(res.token);
      queryClient.clear();
      if (res.user.role === 'mentor') {
        setViewMode('mentor');
        navigate('/mentor/overview');
      } else if (res.user.role === 'admin') {
        setViewMode('router');
        navigate('/router/pipeline');
      } else {
        setViewMode('student');
        navigate(res.user.login_name === 'student_lin' ? '/student/proj-a/workspace' : '/student');
      }
    } catch {
      pushToast('登录失败，请检查账号或密码', 'error');
    } finally {
      setLoading(false);
    }
  };

  const handleDemoPreset = async (preset: 'student_lin' | 'mentor_zhu' | 'admin') => {
    setLoading(true);
    try {
      const res = await demoSwitch(preset);
      setToken(res.token);
      queryClient.clear();
      if (preset === 'mentor_zhu') {
        setViewMode('mentor');
        navigate('/mentor/overview');
      } else if (preset === 'admin') {
        setViewMode('router');
        navigate('/router/pipeline');
      } else {
        setViewMode('student');
        navigate('/student/proj-a/workspace');
      }
    } catch {
      pushToast('演示账号切换失败', 'error');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--bg)] p-6">
      <div className="w-full max-w-[440px] rounded-[12px] border border-[var(--line)] bg-white p-6 shadow-[var(--shadow-sm)]">
        <div className="mb-5 flex items-center gap-2.5">
          <div className="flex h-9 w-9 items-center justify-center rounded-[8px] bg-[#255b99] text-white">
            <Compass className="h-5 w-5" />
          </div>
          <div>
            <h1 className="text-[18px] font-bold text-[var(--navy-dark)]">智研导航 · ResearchAI</h1>
            <p className="text-[12px] text-[var(--muted)]">面向研究生的科研育人与师生协同工作台</p>
          </div>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5">
          <div>
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              账号
            </label>
            <input
              value={loginName}
              onChange={(e) => setLoginName(e.target.value)}
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[13px] outline-none focus:border-[var(--primary-navy)]"
              placeholder="输入登录账号"
            />
          </div>
          <div>
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              密码
            </label>
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[13px] outline-none focus:border-[var(--primary-navy)]"
              placeholder="输入登录密码"
            />
          </div>
          <button
            type="submit"
            disabled={loading}
            className="w-full rounded-[7px] bg-[var(--primary-navy)] py-2 text-[13px] font-semibold text-white hover:bg-[#163a69]"
          >
            {loading ? '登录中…' : '登录工作台'}
          </button>
        </form>

        {showPresets && (
          <>
            <div className="my-5 h-px bg-[var(--line)]" />

            <div>
              <div className="mb-2 text-[12px] font-semibold text-[var(--ink-secondary)]">
                演示环境快捷入口（Demo Preset）
              </div>
              <div className="grid grid-cols-3 gap-2">
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void handleDemoPreset('student_lin')}
                  className="rounded-[7px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-2 text-center text-[12px] font-medium hover:bg-[var(--primary-soft)]"
                >
                  林同学（学生端）
                </button>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void handleDemoPreset('mentor_zhu')}
                  className="rounded-[7px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-2 text-center text-[12px] font-medium hover:bg-[var(--crimson-soft)]"
                >
                  朱芳（导师端）
                </button>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void handleDemoPreset('admin')}
                  className="rounded-[7px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-2 text-center text-[12px] font-medium hover:bg-[var(--teal-soft)]"
                >
                  模型调度视角
                </button>
              </div>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
