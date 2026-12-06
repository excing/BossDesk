import React, { useEffect, useState } from 'react';
import { Check, Copy, Loader2 } from 'lucide-react';

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
type ButtonSize = 'sm' | 'md';

const VARIANT_CLASSES: Record<ButtonVariant, string> = {
  primary: 'bg-accent text-accent-fg hover:opacity-90 border-transparent',
  secondary: 'bg-surface text-ink border-line hover:bg-subtle',
  ghost: 'bg-transparent text-muted hover:text-ink hover:bg-subtle border-transparent',
  danger: 'bg-danger text-white hover:opacity-90 border-transparent',
};

const SIZE_CLASSES: Record<ButtonSize, string> = {
  sm: 'h-8 px-2.5 text-xs gap-1.5',
  md: 'h-9 px-3.5 text-sm gap-2',
};

export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  loading?: boolean;
}

export const Button: React.FC<ButtonProps> = ({
  variant = 'secondary',
  size = 'md',
  loading = false,
  disabled,
  className = '',
  children,
  type = 'button',
  ...rest
}) => (
  <button
    type={type}
    disabled={disabled || loading}
    className={`inline-flex items-center justify-center rounded-lg border font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/40 disabled:pointer-events-none disabled:opacity-50 ${VARIANT_CLASSES[variant]} ${SIZE_CLASSES[size]} ${className}`}
    {...rest}
  >
    {loading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
    {children}
  </button>
);

const controlBase =
  'w-full rounded-lg border border-line bg-surface px-3 text-sm text-ink placeholder:text-muted/70 transition-colors focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent/20 disabled:opacity-60';

export const Input: React.FC<React.InputHTMLAttributes<HTMLInputElement>> = ({ className = '', ...rest }) => (
  <input className={`h-9 ${controlBase} ${className}`} {...rest} />
);

export const Select: React.FC<React.SelectHTMLAttributes<HTMLSelectElement>> = ({ className = '', children, ...rest }) => (
  <select className={`h-9 ${controlBase} ${className}`} {...rest}>
    {children}
  </select>
);

export const Textarea: React.FC<React.TextareaHTMLAttributes<HTMLTextAreaElement>> = ({ className = '', ...rest }) => (
  <textarea className={`min-h-[84px] py-2 ${controlBase} ${className}`} {...rest} />
);

export const Field: React.FC<{ label: string; children: React.ReactNode; className?: string }> = ({
  label,
  children,
  className = '',
}) => (
  <label className={`block space-y-1.5 ${className}`}>
    <span className="block text-xs font-medium text-muted">{label}</span>
    {children}
  </label>
);

export const LoadingSpinner: React.FC<{ label?: string; className?: string }> = ({ label, className = 'min-h-[14rem]' }) => (
  <div className={`flex items-center justify-center ${className}`} role="status" aria-label={label || 'Loading'}>
    <Loader2 className="h-5 w-5 animate-spin text-muted" />
  </div>
);

export const EmptyState: React.FC<{ title: string; action?: React.ReactNode }> = ({ title, action }) => (
  <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed border-line bg-surface/50 px-6 py-12 text-center">
    <p className="text-sm text-muted">{title}</p>
    {action}
  </div>
);

export const ErrorBanner: React.FC<{ message: string; onRetry?: () => void; retryLabel?: string }> = ({
  message,
  onRetry,
  retryLabel,
}) => (
  <div
    role="alert"
    className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/30 bg-danger/10 px-3.5 py-2.5 text-sm text-danger"
  >
    <span>{message}</span>
    {onRetry ? (
      <Button size="sm" variant="ghost" onClick={onRetry} className="text-danger hover:bg-danger/10">
        {retryLabel || 'Retry'}
      </Button>
    ) : null}
  </div>
);

export const CopyButton: React.FC<{ value: string; label: string; copiedLabel: string; className?: string }> = ({
  value,
  label,
  copiedLabel,
  className = '',
}) => {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1600);
    return () => window.clearTimeout(timer);
  }, [copied]);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };

  return (
    <Button size="sm" variant="secondary" onClick={handleCopy} className={className}>
      {copied ? <Check className="h-3.5 w-3.5 text-success" /> : <Copy className="h-3.5 w-3.5" />}
      <span>{copied ? copiedLabel : label}</span>
    </Button>
  );
};
