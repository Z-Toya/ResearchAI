import * as DialogPrimitive from '@radix-ui/react-dialog';
import { X } from 'lucide-react';
import type { ReactNode } from 'react';

export function Sheet({
  open,
  onOpenChange,
  title,
  subtitle,
  children,
  widthClass = 'w-[430px]',
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  subtitle?: string;
  children: ReactNode;
  widthClass?: string;
}) {
  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-50 bg-[#0f243c]/30" />
        <DialogPrimitive.Content
          className={`fixed right-0 top-0 z-50 flex h-screen ${widthClass} max-w-[92vw] flex-col border-l border-[var(--line)] bg-white shadow-[var(--shadow-lg)] focus:outline-none`}
        >
          <div className="flex items-center justify-between border-b border-[var(--line)] px-[18px] py-[14px]">
            <div>
              <DialogPrimitive.Title className="text-[14px] font-bold text-[var(--navy-dark)]">
                {title}
              </DialogPrimitive.Title>
              {subtitle && (
                <DialogPrimitive.Description className="text-[11.5px] text-[var(--muted)]">
                  {subtitle}
                </DialogPrimitive.Description>
              )}
            </div>
            <DialogPrimitive.Close
              aria-label="关闭抽屉"
              className="rounded-[6px] p-1.5 text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
            >
              <X className="h-4 w-4" />
            </DialogPrimitive.Close>
          </div>
          {children}
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
