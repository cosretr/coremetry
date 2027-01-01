import type { ComponentProps, ReactNode } from 'react';
import { Input } from '@/components/shadcn/input';
import { NativeSelect } from '@/components/shadcn/native-select';
import { cn } from '@/lib/cn';

// Alarm formunun yapı taşları: soru satırı ve satır içi kutular. Kutuların görünür
// etiketi yoktur (soru solda yazar), bu yüzden `label` erişilebilir ad olarak zorunludur.

const SURFACE = 'h-8 bg-field border-(--border-control) text-[length:var(--fs-sm)] md:text-[length:var(--fs-sm)] dark:bg-field';

/** Bir soru: solda adı, sağda kutuları; dar ekranda alt alta. */
export function RuleRow({ name, label, children }: { name: string; label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} data-rule-row={name} className="flex flex-wrap items-start gap-x-3 gap-y-1">
      <div className="w-28 shrink-0 pt-1.5 text-sm font-medium">{label}</div>
      <div className="flex min-w-64 flex-1 flex-col gap-2">{children}</div>
    </div>
  );
}

export const RuleLine = ({ children }: { children: ReactNode }) => (
  <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">{children}</div>
);

export const RuleHint = ({ children }: { children: ReactNode }) => <div className="text-xs text-(--text3)">{children}</div>;

export const RuleError = ({ children }: { children: ReactNode }) => (children ? <div role="alert" className="field-error">{children}</div> : null);

export function InlineSelect({ label, className, ...p }: { label: string } & Omit<ComponentProps<'select'>, 'size'>) {
  return <NativeSelect size="sm" aria-label={label} className={cn(SURFACE, className)} {...p} />;
}

export function InlineInput({ label, className, ...p }: { label: string } & ComponentProps<'input'>) {
  return <Input aria-label={label} className={cn(SURFACE, className)} {...p} />;
}

/** Sayı kutusu; boş bırakmak 0 değil "yazılmadı"dır. Birim kutunun yanında yazar. */
export function InlineNumber({ value, onValue, unit, unitFirst, className, ...p }: {
  label: string;
  value: number | undefined;
  onValue: (v: number | undefined) => void;
  unit?: string;
  /** Türkçede yüzde sayıdan önce yazılır. */
  unitFirst?: boolean;
} & Omit<ComponentProps<'input'>, 'value' | 'onChange' | 'type'>) {
  return (
    <span className="inline-flex items-center gap-1">
      {unit && unitFirst && <span>{unit}</span>}
      <InlineInput type="number" step="any" className={cn('w-24', className)} value={value ?? ''}
        onChange={e => onValue(e.target.value === '' ? undefined : Number(e.target.value))} {...p} />
      {unit && !unitFirst && <span>{unit}</span>}
    </span>
  );
}
