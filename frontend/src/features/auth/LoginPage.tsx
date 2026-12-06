import { useQueryClient } from '@tanstack/react-query';
import { AlertCircle, Compass, GraduationCap, UserCheck } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  completeOnboard,
  login,
  registerAccount,
} from '@/services/api/auth';
import { setToken } from '@/services/http';
import { useUiStore } from '@/stores/useUiStore';
import { ApiError } from '@/types/api';

type ErrorField = 'login_name' | 'display_name' | 'password' | 'mentor_id' | 'portal' | 'general' | null;

export function LoginPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const setViewMode = useUiStore((s) => s.setViewMode);

  const [portalRole, setPortalRole] = useState<'student' | 'mentor'>('student');
  const [authMode, setAuthMode] = useState<'login' | 'register'>('login');

  const [loginName, setLoginName] = useState('');
  const [password, setPassword] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [grade, setGrade] = useState('');
  const [major, setMajor] = useState('');
  const [mentorId, setMentorId] = useState('');
  const [projectName, setProjectName] = useState('');
  const [loading, setLoading] = useState(false);

  const [formError, setFormError] = useState<string | null>(null);
  const [errorField, setErrorField] = useState<ErrorField>(null);

  const clearErrors = () => {
    if (formError) setFormError(null);
    if (errorField) setErrorField(null);
  };

  const switchPortal = (nextPortal: 'student' | 'mentor') => {
    setPortalRole(nextPortal);
    setFormError(null);
    setErrorField(null);
  };

  const switchAuthMode = (nextMode: 'login' | 'register') => {
    setAuthMode(nextMode);
    setFormError(null);
    setErrorField(null);
  };

  const routeAfterAuth = async (user: { role: string; onboarded?: boolean }) => {
    if (user.role === 'mentor') {
      setViewMode('mentor');
      navigate('/mentor/overview');
      return;
    }
    if (user.role === 'admin') {
      setViewMode('router');
      navigate('/router/pipeline');
      return;
    }
    setViewMode('student');
    if (user.onboarded === false) {
      sessionStorage.setItem('rai_first_login_planning', '1');
      try {
        await completeOnboard();
      } catch {
        // Ignore non-fatal onboard flag error
      }
    }
    navigate('/student');
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    clearErrors();

    const trimmedLogin = loginName.trim();
    const trimmedName = displayName.trim();
    const trimmedMentor = mentorId.trim();

    if (!trimmedLogin) {
      setErrorField('login_name');
      setFormError(
        portalRole === 'student' ? '请输入学生登录账号或学号' : '请输入导师登录账号或工号',
      );
      return;
    }
    if (authMode === 'register' && trimmedLogin.length < 3) {
      setErrorField('login_name');
      setFormError('注册登录账号长度不能少于 3 个字符');
      return;
    }
    if (authMode === 'register' && !trimmedName) {
      setErrorField('display_name');
      setFormError('请填写真实姓名');
      return;
    }
    if (!password) {
      setErrorField('password');
      setFormError('请输入登录密码');
      return;
    }
    if (authMode === 'register' && password.length < 6) {
      setErrorField('password');
      setFormError('注册密码长度不能少于 6 位');
      return;
    }

    setLoading(true);
    try {
      const res =
        authMode === 'login'
          ? await login(trimmedLogin, password, portalRole)
          : await registerAccount({
              login_name: trimmedLogin,
              password,
              name: trimmedName || trimmedLogin,
              role: portalRole,
              grade: portalRole === 'student' ? grade.trim() || undefined : undefined,
              major: portalRole === 'student' ? major.trim() || undefined : undefined,
              mentor_id:
                portalRole === 'student' && trimmedMentor ? trimmedMentor : undefined,
              project_name:
                portalRole === 'student' && projectName.trim()
                  ? projectName.trim()
                  : undefined,
            });
      setToken(res.token);
      queryClient.clear();
      if (authMode === 'register') {
        pushToast(
          portalRole === 'student'
            ? '学生账号注册成功，正在进入选题条件设置…'
            : '导师账号注册成功，欢迎进入督导工作台',
          'success',
        );
      }
      await routeAfterAuth(res.user);
    } catch (err) {
      if (err instanceof ApiError) {
        const msg = err.message || '';
        if (err.http_status === 404) {
          if (msg.includes('指导老师') || msg.includes('导师账户')) {
            setErrorField('mentor_id');
            setFormError(msg);
          } else {
            setErrorField('login_name');
            setFormError(
              msg ||
                (portalRole === 'mentor'
                  ? '该导师账号不存在，请检查账号或切换至「注册导师账号」'
                  : '该学生账号不存在，请检查账号或切换至「注册学生账号」'),
            );
          }
          return;
        }
        if (err.http_status === 401) {
          setErrorField('password');
          setFormError(msg || '账号与密码不匹配（登录密码不正确），请核对后重新输入');
          return;
        }
        if (err.http_status === 403) {
          setErrorField('portal');
          setFormError(
            msg ||
              (portalRole === 'student'
                ? '该账号为导师账号，请切换至顶部「导师端入口」登录'
                : '该账号为学生账号，请切换至顶部「学生端入口」登录'),
          );
          return;
        }
        if (err.http_status === 409) {
          setErrorField('login_name');
          setFormError(msg || '该登录账号已被注册，请直接点击「账号登录」或更换其他账号名');
          return;
        }
        if (msg.includes('指导老师') || msg.includes('导师')) {
          setErrorField('mentor_id');
        } else if (msg.includes('密码')) {
          setErrorField('password');
        } else if (msg.includes('账号')) {
          setErrorField('login_name');
        } else {
          setErrorField('general');
        }
        setFormError(
          msg || (authMode === 'login' ? '登录失败，请检查输入的账号与密码' : '注册失败，请检查填写内容'),
        );
      } else {
        setErrorField('general');
        setFormError('网络连接异常，请稍后重试');
      }
    } finally {
      setLoading(false);
    }
  };

  const inputBorder = (field: ErrorField) =>
    errorField === field
      ? 'border-[#e03131] bg-[#fff9f9] focus:border-[#c92a2a]'
      : 'border-[var(--line-strong)] focus:border-[var(--primary-navy)]';

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--bg)] p-6">
      <div className="w-full max-w-[460px] rounded-[14px] border border-[var(--line)] bg-white p-6 shadow-[var(--shadow-sm)]">
        <div className="mb-4 flex items-center gap-2.5">
          <div
            className={`flex h-9 w-9 items-center justify-center rounded-[8px] text-white ${
              portalRole === 'mentor' ? 'bg-[var(--crimson)]' : 'bg-[#255b99]'
            }`}
          >
            <Compass className="h-5 w-5" />
          </div>
          <div>
            <h1 className="text-[18px] font-bold text-[var(--navy-dark)]">
              智研导航 · {portalRole === 'student' ? '学生科研端' : '导师督导端'}
            </h1>
            <p className="text-[12px] text-[var(--muted)]">
              学生端与导师端独立登录与注册，按各自身份空间隔离运行
            </p>
          </div>
        </div>

        {/* Portal Separation Tabs: Student Portal vs Mentor Portal */}
        <div
          role="tablist"
          aria-label="登录端口选择"
          className="mb-4 grid grid-cols-2 gap-1.5 rounded-[9px] bg-[#edf1f6] p-1"
        >
          <button
            type="button"
            role="tab"
            aria-selected={portalRole === 'student'}
            onClick={() => switchPortal('student')}
            className={`inline-flex items-center justify-center gap-1.5 rounded-[7px] py-2 text-[13px] font-semibold transition ${
              portalRole === 'student'
                ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
            }`}
          >
            <GraduationCap className="h-4 w-4" />
            学生端入口
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={portalRole === 'mentor'}
            onClick={() => switchPortal('mentor')}
            className={`inline-flex items-center justify-center gap-1.5 rounded-[7px] py-2 text-[13px] font-semibold transition ${
              portalRole === 'mentor'
                ? 'bg-white text-[var(--crimson)] shadow-[var(--shadow-sm)]'
                : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
            }`}
          >
            <UserCheck className="h-4 w-4" />
            导师端入口
          </button>
        </div>

        {/* Login vs Register Switch */}
        <div className="mb-3.5 flex items-center justify-between border-b border-[var(--line)] pb-2 text-[12.5px]">
          <div className="flex gap-4">
            <button
              type="button"
              onClick={() => switchAuthMode('login')}
              className={`pb-1 font-semibold ${
                authMode === 'login'
                  ? 'border-b-2 border-[var(--primary-navy)] text-[var(--navy-dark)]'
                  : 'text-[var(--muted)] hover:text-[var(--ink)]'
              }`}
            >
              账号登录
            </button>
            <button
              type="button"
              onClick={() => switchAuthMode('register')}
              className={`pb-1 font-semibold ${
                authMode === 'register'
                  ? 'border-b-2 border-[var(--primary-navy)] text-[var(--navy-dark)]'
                  : 'text-[var(--muted)] hover:text-[var(--ink)]'
              }`}
            >
              注册{portalRole === 'student' ? '学生' : '导师'}账号
            </button>
          </div>
          <span className="text-[11px] text-[var(--muted)]">
            {portalRole === 'student' ? '研究生科研工作台' : '导师督导与审阅中心'}
          </span>
        </div>

        <form noValidate onSubmit={handleSubmit} className="space-y-3">
          <div>
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              登录账号
            </label>
            <input
              value={loginName}
              onChange={(e) => {
                setLoginName(e.target.value);
                clearErrors();
              }}
              aria-invalid={errorField === 'login_name'}
              className={`w-full rounded-[7px] border px-3 py-2 text-[13px] outline-none ${inputBorder('login_name')}`}
              placeholder={
                portalRole === 'student'
                  ? '输入学生登录账号或学号（至少 3 位）'
                  : '输入导师登录账号或账户 ID（至少 3 位）'
              }
            />
            {errorField === 'login_name' && formError && (
              <p className="mt-1 text-[12px] font-medium text-[#c92a2a]">{formError}</p>
            )}
          </div>

          {authMode === 'register' && (
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                真实姓名
              </label>
              <input
                value={displayName}
                onChange={(e) => {
                  setDisplayName(e.target.value);
                  clearErrors();
                }}
                aria-invalid={errorField === 'display_name'}
                className={`w-full rounded-[7px] border px-3 py-2 text-[13px] outline-none ${inputBorder('display_name')}`}
                placeholder={portalRole === 'student' ? '例如：张同学' : '例如：王教授'}
              />
              {errorField === 'display_name' && formError && (
                <p className="mt-1 text-[12px] font-medium text-[#c92a2a]">{formError}</p>
              )}
            </div>
          )}

          <div>
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              登录密码
            </label>
            <input
              type="password"
              value={password}
              onChange={(e) => {
                setPassword(e.target.value);
                clearErrors();
              }}
              aria-invalid={errorField === 'password'}
              className={`w-full rounded-[7px] border px-3 py-2 text-[13px] outline-none ${inputBorder('password')}`}
              placeholder={authMode === 'register' ? '设置登录密码（至少 6 位）' : '输入登录密码'}
            />
            {errorField === 'password' && formError && (
              <p className="mt-1 text-[12px] font-medium text-[#c92a2a]">{formError}</p>
            )}
          </div>

          {authMode === 'register' && portalRole === 'student' && (
            <>
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    年级（选填）
                  </label>
                  <input
                    value={grade}
                    onChange={(e) => setGrade(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                    placeholder="如：2025级硕士"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    专业方向（选填）
                  </label>
                  <input
                    value={major}
                    onChange={(e) => setMajor(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                    placeholder="如：计算机技术"
                  />
                </div>
              </div>

              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  指导老师账户 ID（选填，也可注册后在课题空间输入绑定）
                </label>
                <input
                  aria-label="指导老师账户ID"
                  value={mentorId}
                  onChange={(e) => {
                    setMentorId(e.target.value);
                    clearErrors();
                  }}
                  aria-invalid={errorField === 'mentor_id'}
                  className={`w-full rounded-[7px] border px-3 py-2 text-[12.5px] outline-none ${inputBorder('mentor_id')}`}
                  placeholder="输入指导老师账户 ID 或登录账号（留空可暂不绑定）"
                />
                {errorField === 'mentor_id' && formError && (
                  <p className="mt-1 text-[12px] font-medium text-[#c92a2a]">{formError}</p>
                )}
              </div>

              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  初始课题名称（选填）
                </label>
                <input
                  value={projectName}
                  onChange={(e) => setProjectName(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                  placeholder="留空将自动为您创建个人科研课题空间"
                />
              </div>
            </>
          )}

          {formError && (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-[8px] border border-[#f5b5b5] bg-[#fff5f5] px-3 py-2.5 text-[12.5px] font-medium text-[#c92a2a]"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-[#c92a2a]" />
              <div className="flex-1 space-y-1">
                <div>{formError}</div>
                {errorField === 'portal' && (
                  <button
                    type="button"
                    onClick={() => switchPortal(portalRole === 'student' ? 'mentor' : 'student')}
                    className="underline hover:text-[#9e1c1c]"
                  >
                    点击此处立即切换至{portalRole === 'student' ? '导师端入口' : '学生端入口'}
                  </button>
                )}
                {authMode === 'login' && formError.includes('不存在') && (
                  <button
                    type="button"
                    onClick={() => switchAuthMode('register')}
                    className="underline hover:text-[#9e1c1c]"
                  >
                    没有账号？点击此处直接注册{portalRole === 'student' ? '学生' : '导师'}账号
                  </button>
                )}
                {authMode === 'register' && formError.includes('已被注册') && (
                  <button
                    type="button"
                    onClick={() => switchAuthMode('login')}
                    className="underline hover:text-[#9e1c1c]"
                  >
                    已有该账号？点击此处切换至账号登录
                  </button>
                )}
              </div>
            </div>
          )}

          <button
            type="submit"
            disabled={loading}
            className={`w-full rounded-[7px] py-2 text-[13px] font-semibold text-white disabled:opacity-60 ${
              portalRole === 'mentor'
                ? 'bg-[var(--crimson)] hover:bg-[#9e312e]'
                : 'bg-[var(--primary-navy)] hover:bg-[#163a69]'
            }`}
          >
            {loading
              ? '正在提交…'
              : authMode === 'login'
                ? `登录${portalRole === 'student' ? '学生科研端' : '导师督导端'}`
                : `注册并进入${portalRole === 'student' ? '学生科研端' : '导师督导端'}`}
          </button>
        </form>
      </div>
    </div>
  );
}
