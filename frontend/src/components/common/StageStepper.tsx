const STAGES = ['课题建立', '文献梳理', '核心实验', '论文撰写', '答辩归档'];

export function StageStepper({ currentStageIdx }: { currentStageIdx: number }) {
  return (
    <div className="mt-3 grid grid-cols-5 gap-2">
      {STAGES.map((name, idx) => {
        const isDone = idx < currentStageIdx;
        const isCurrent = idx === currentStageIdx;
        return (
          <div
            key={name}
            className={`rounded-[8px] border px-3 py-2.5 ${
              isDone
                ? 'border-[#c3e6d3] bg-[var(--green-soft)]'
                : isCurrent
                  ? 'border-[#a3c2e8] bg-[var(--primary-soft)]'
                  : 'border-[var(--line)] bg-[var(--surface-subtle)]'
            }`}
          >
            <div
              className={`text-[11px] ${
                isDone
                  ? 'font-semibold text-[var(--green)]'
                  : isCurrent
                    ? 'font-semibold text-[var(--primary-navy)]'
                    : 'text-[var(--muted)]'
              }`}
            >
              {isDone ? '已完成' : isCurrent ? '进行中' : '待开展'}
            </div>
            <div className="mt-0.5 text-[13px] font-semibold text-[var(--navy-dark)]">
              0{idx + 1} {name}
            </div>
          </div>
        );
      })}
    </div>
  );
}
