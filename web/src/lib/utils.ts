import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';

export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}

export function formatRelativeExpiry(expiresAt: string | null): {
  label: string;
  expired: boolean;
} {
  if (!expiresAt) {
    return { label: 'Never expires', expired: false };
  }
  const diffMs = new Date(expiresAt).getTime() - Date.now();
  if (diffMs <= 0) {
    return { label: 'Expired', expired: true };
  }
  const hours = Math.floor(diffMs / 3_600_000);
  if (hours < 1) {
    const mins = Math.max(1, Math.floor(diffMs / 60_000));
    return { label: `Expires in ${mins}m`, expired: false };
  }
  if (hours < 48) {
    return { label: `Expires in ${hours}h`, expired: false };
  }
  const days = Math.floor(hours / 24);
  return { label: `Expires in ${days}d`, expired: false };
}

export function formatShortDate(iso: string): string {
  const d = new Date(iso);
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric' });
}
