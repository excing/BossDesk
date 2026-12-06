import React from 'react';
import type { Tone } from './statusMeta';

const TONE_CLASSES: Record<Tone, string> = {
  neutral: 'bg-subtle text-muted border-line',
  accent: 'bg-accent/10 text-accent border-accent/20',
  success: 'bg-success/10 text-success border-success/20',
  warning: 'bg-warning/10 text-warning border-warning/20',
  danger: 'bg-danger/10 text-danger border-danger/20',
};

export interface BadgeProps {
  tone?: Tone;
  dotClass?: string;
  children: React.ReactNode;
  className?: string;
}

export const Badge: React.FC<BadgeProps> = ({ tone = 'neutral', dotClass, children, className = '' }) => (
  <span
    className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium leading-4 ${TONE_CLASSES[tone]} ${className}`}
  >
    {dotClass ? <span className={`h-1.5 w-1.5 rounded-full ${dotClass}`} /> : null}
    {children}
  </span>
);
