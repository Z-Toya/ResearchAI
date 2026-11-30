import type { ReactNode } from 'react';

export type TagTone = 'neutral' | 'blue' | 'teal' | 'green' | 'amber' | 'red';

const TONE_CLASSES: Record<TagTone, string> = {
  neutral: 'bg-[#eef2f6] text-[var(--ink-secondary)]',
  blue: 'bg-[var(--primary-soft)] text-[var(--primary-navy)]',
  teal: 'bg-[var(--teal-soft)] text-[var(--teal)]',
  green: 'bg-[var(--green-soft)] text-[var(--green)]',
  amber: 'bg-[var(--amber-soft)] text-[var(--amber)]',
  red: 'bg-[var(--crimson-soft)] text-[var(--crimson)]',
};

export function StatusTag({
  tone = 'neutral',
  children,
  className = '',
}: {
  tone?: TagTone;
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      className={`inline-flex items-center gap-1 whitespace-nowrap rounded-[5px] px-2 py-0.5 text-[11.5px] font-medium ${TONE_CLASSES[tone]} ${className}`}
    >
      {children}
    </span>
  );
}
