import { Minus, PanelRightOpen } from 'lucide-react';
import { useEffect, useId, useRef, useState, type ReactNode } from 'react';

export function CollapsibleAsideLayout({ children, header, aside, label, columnsClassName }: {
  children: ReactNode;
  header: ReactNode;
  aside: ReactNode;
  label: string;
  columnsClassName: string;
}) {
  const [collapsed, setCollapsed] = useState(false);
  const panelId = useId();
  const collapseButton = useRef<HTMLButtonElement>(null);
  const expandButton = useRef<HTMLButtonElement>(null);
  const hasToggled = useRef(false);

  useEffect(() => {
    if (hasToggled.current) {
      (collapsed ? expandButton : collapseButton).current?.focus();
    }
  }, [collapsed]);

  const togglePanel = () => {
    hasToggled.current = true;
    setCollapsed((value) => !value);
  };
  const buttonClassName = 'inline-flex shrink-0 items-center gap-1.5 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--primary-soft)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--primary-navy)]';

  return (
    <div className={`grid grid-cols-1 items-start gap-4 ${collapsed ? '' : columnsClassName}`}>
      <div className="min-w-0">
        {collapsed && (
          <div className="mb-3 flex justify-end">
            <button ref={expandButton} type="button" onClick={togglePanel} aria-expanded={false} aria-controls={panelId} className={buttonClassName}>
              <PanelRightOpen className="h-3.5 w-3.5" aria-hidden="true" />
              展开{label}
            </button>
          </div>
        )}
        {children}
      </div>
      <aside id={panelId} hidden={collapsed} aria-label={label} className="min-w-0 rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex items-start justify-between gap-3">
          <div className="min-w-0 flex-1">{header}</div>
          <button ref={collapseButton} type="button" onClick={togglePanel} aria-label={`收起${label}`} title={`收起${label}`} aria-expanded={true} aria-controls={panelId} className={buttonClassName}>
            <Minus className="h-3.5 w-3.5" aria-hidden="true" />
            最小化
          </button>
        </div>
        {aside}
      </aside>
    </div>
  );
}
