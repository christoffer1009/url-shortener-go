import { BarChart3, Globe, MousePointerClick } from 'lucide-react';
import { useEffect, useState } from 'react';
import { api, type LinkItem, type LinkStatsResponse } from '../lib/api';
import { formatShortDate } from '../lib/utils';
import { Dialog } from './ui/dialog';

interface AnalyticsModalProps {
  link: LinkItem | null;
  onClose: () => void;
}

export function AnalyticsModal({ link, onClose }: AnalyticsModalProps) {
  const [stats, setStats] = useState<LinkStatsResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!link) {
      setStats(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    api
      .getStats(link.code, 14)
      .then((res) => {
        if (!cancelled) setStats(res);
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Failed to load analytics');
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [link]);

  if (!link) return null;

  const daily = stats?.daily_clicks ?? [];
  const rawMax = daily.reduce((m, d) => Math.max(m, d.clicks), 0);
  const tickStep = Math.max(1, Math.ceil(rawMax / 4));
  const yMax = tickStep * 4;
  const yTicks = [0, tickStep, tickStep * 2, tickStep * 3, yMax];

  const chartW = 520;
  const chartH = 180;
  const padL = 34;
  const padR = 12;
  const padT = 14;
  const padB = 28;
  const plotW = chartW - padL - padR;
  const plotH = chartH - padT - padB;
  const barGap = 6;
  const barW = daily.length > 0 ? Math.max(8, (plotW - barGap * (daily.length - 1)) / daily.length) : 16;

  const maxRef = stats?.top_referrers.reduce((m, r) => Math.max(m, r.clicks), 1) ?? 1;

  return (
    <Dialog
      open={Boolean(link)}
      onClose={onClose}
      title={`Analytics · /${link.code}`}
      description={link.title || link.original_url}
      className="max-w-2xl"
    >
      {loading && (
        <div className="py-12 text-center text-sm text-muted-foreground">Loading telemetry...</div>
      )}

      {error && (
        <div className="rounded-lg border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive">
          {error}
        </div>
      )}

      {!loading && stats && (
        <div className="space-y-5" data-testid="analytics-modal-content">
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <div className="rounded-lg border border-border bg-muted/50 p-3">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <MousePointerClick className="h-3.5 w-3.5" /> Total Clicks
              </div>
              <div className="mt-1 text-2xl font-bold tabular-nums">
                {stats.link.clicks_count.toLocaleString()}
              </div>
            </div>
            <div className="rounded-lg border border-border bg-muted/50 p-3">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <BarChart3 className="h-3.5 w-3.5" /> 14-Day Window
              </div>
              <div className="mt-1 text-2xl font-bold tabular-nums">
                {daily.reduce((sum, d) => sum + d.clicks, 0).toLocaleString()}
              </div>
            </div>
            <div className="col-span-2 rounded-lg border border-border bg-muted/50 p-3 sm:col-span-1">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Globe className="h-3.5 w-3.5" /> Top Source
              </div>
              <div className="mt-1 truncate text-base font-semibold">
                {stats.top_referrers[0]?.source ?? 'No traffic yet'}
              </div>
            </div>
          </div>

          <div className="rounded-lg border border-border p-4">
            <div className="mb-2 flex items-center justify-between">
              <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                Daily Redirects (Last 14 Days · UTC)
              </h4>
              <span className="font-mono text-xs text-muted-foreground">async batch worker</span>
            </div>
            <svg viewBox={`0 0 ${chartW} ${chartH}`} className="w-full h-44" role="img" aria-label="14-day click chart">
              {yTicks.map((tick) => {
                const y = padT + plotH - (tick / yMax) * plotH;
                return (
                  <g key={tick}>
                    <line
                      x1={padL}
                      x2={chartW - padR}
                      y1={y}
                      y2={y}
                      stroke="currentColor"
                      className="text-border"
                      strokeDasharray={tick === 0 ? undefined : '3 3'}
                    />
                    <text
                      x={padL - 8}
                      y={y + 3.5}
                      textAnchor="end"
                      className="fill-muted-foreground text-[10px] tabular-nums"
                    >
                      {tick}
                    </text>
                  </g>
                );
              })}

              {daily.map((d, idx) => {
                const x = padL + idx * (barW + barGap);
                const h = d.clicks > 0 ? Math.max(3, (d.clicks / yMax) * plotH) : 0;
                const y = padT + plotH - h;
                const showLabel = idx === 0 || idx === 4 || idx === 9 || idx === daily.length - 1;
                return (
                  <g key={d.date}>
                    <rect
                      x={x}
                      y={y}
                      width={barW}
                      height={h}
                      rx={3}
                      className="fill-sky-600 dark:fill-sky-400 transition-opacity hover:opacity-80"
                    >
                      <title>{`${d.date}: ${d.clicks} clicks`}</title>
                    </rect>
                    {showLabel && (
                      <text
                        x={x + barW / 2}
                        y={chartH - 8}
                        textAnchor="middle"
                        className="fill-muted-foreground text-[10px]"
                      >
                        {formatShortDate(d.date + 'T00:00:00Z')}
                      </text>
                    )}
                  </g>
                );
              })}
            </svg>
          </div>

          <div>
            <h4 className="mb-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
              Top Referrers
            </h4>
            {stats.top_referrers.length === 0 ? (
              <p className="rounded-lg border border-dashed border-border p-4 text-center text-sm text-muted-foreground">
                No clicks recorded yet. Open the short link to see real-time attribution.
              </p>
            ) : (
              <div className="space-y-2">
                {stats.top_referrers.map((ref) => {
                  const pct = Math.max(4, Math.round((ref.clicks / maxRef) * 100));
                  return (
                    <div key={ref.source} className="space-y-1">
                      <div className="flex items-center justify-between text-xs">
                        <span className="font-mono text-foreground">{ref.source}</span>
                        <span className="tabular-nums text-muted-foreground">
                          {ref.clicks} clicks
                        </span>
                      </div>
                      <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                        <div
                          className="h-full rounded-full bg-sky-600 dark:bg-sky-400"
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </Dialog>
  );
}
