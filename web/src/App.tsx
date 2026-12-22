import {
  Activity,
  BarChart3,
  Check,
  Clock,
  Copy,
  Database,
  ExternalLink,
  FileCode2,
  Link2,
  Moon,
  MousePointerClick,
  QrCode,
  RefreshCw,
  Search,
  Sparkles,
  Sun,
  Trash2,
  Zap,
} from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useState } from 'react';
import { Toaster, toast } from 'sonner';
import { AnalyticsModal } from './components/AnalyticsModal';
import { QRModal } from './components/QRModal';
import { Button } from './components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from './components/ui/card';
import { Dialog } from './components/ui/dialog';
import {
  APIError,
  api,
  type LinkItem,
  type ListLinksResponse,
  type MetricsResponse,
} from './lib/api';
import { useTheme } from './lib/theme';
import { cn, formatRelativeExpiry, formatShortDate } from './lib/utils';

const EXPIRY_OPTIONS = [
  { label: 'Never expires', value: '' },
  { label: '1 hour', value: '1' },
  { label: '24 hours', value: '24' },
  { label: '7 days', value: '168' },
  { label: '30 days', value: '720' },
];

export function App() {
  const { theme, toggleTheme } = useTheme();

  const [linksData, setLinksData] = useState<ListLinksResponse>({
    items: [],
    total: 0,
    active_count: 0,
    expired_count: 0,
    total_clicks: 0,
  });
  const [metrics, setMetrics] = useState<MetricsResponse | null>(null);
  const [search, setSearch] = useState('');
  const [loading, setLoading] = useState(true);

  // Create form state
  const [originalUrl, setOriginalUrl] = useState('');
  const [customAlias, setCustomAlias] = useState('');
  const [title, setTitle] = useState('');
  const [expiresHours, setExpiresHours] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [justCreated, setJustCreated] = useState<LinkItem | null>(null);
  const [copiedCode, setCopiedCode] = useState<string | null>(null);

  // Modals
  const [qrLink, setQrLink] = useState<LinkItem | null>(null);
  const [analyticsLink, setAnalyticsLink] = useState<LinkItem | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<LinkItem | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadData = useCallback(async (query: string) => {
    try {
      const [linksRes, metricsRes] = await Promise.all([api.listLinks(query), api.getMetrics()]);
      setLinksData(linksRes);
      setMetrics(metricsRes);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load links');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadData(search);
    }, 150);
    return () => clearTimeout(timer);
  }, [search, loadData]);

  const handleCopy = async (link: LinkItem) => {
    try {
      await navigator.clipboard.writeText(link.short_url);
      setCopiedCode(link.code);
      toast.success(`Copied ${link.short_url}`);
      setTimeout(() => setCopiedCode((cur) => (cur === link.code ? null : cur)), 1800);
    } catch {
      toast.error('Clipboard access denied');
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setSubmitting(true);

    try {
      const created = await api.createLink({
        original_url: originalUrl.trim(),
        custom_alias: customAlias.trim() || undefined,
        title: title.trim() || undefined,
        expires_in_hours: expiresHours ? Number(expiresHours) : undefined,
      });
      setJustCreated(created);
      setOriginalUrl('');
      setCustomAlias('');
      setTitle('');
      setExpiresHours('');
      toast.success(`Short link /${created.code} created`);
      await loadData(search);
    } catch (err) {
      const msg = err instanceof APIError ? err.message : 'Unable to create short link';
      setFormError(msg);
      toast.error(msg);
    } finally {
      setSubmitting(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await api.deleteLink(deleteTarget.code);
      toast.success(`Deleted /${deleteTarget.code} and evicted cache`);
      if (justCreated?.code === deleteTarget.code) {
        setJustCreated(null);
      }
      setDeleteTarget(null);
      await loadData(search);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Delete failed');
    } finally {
      setDeleting(false);
    }
  };

  const cacheHitRate = metrics ? `${metrics.cache.hit_rate.toFixed(1)}%` : '—';

  return (
    <div className="min-h-screen bg-background text-foreground">
      <Toaster richColors position="bottom-right" theme={theme} />

      {/* Header */}
      <header className="sticky top-0 z-30 border-b border-border bg-card/85 backdrop-blur-md">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between gap-4 px-4 sm:px-6">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-primary text-primary-foreground shadow-xs">
              <Link2 className="h-4 w-4" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <span className="text-sm font-bold tracking-tight">ShortLink</span>
                <span className="rounded-md border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] font-medium text-muted-foreground">
                  Go + Cache-Aside
                </span>
              </div>
              <p className="hidden text-xs text-muted-foreground sm:block">
                Unbiased Base62 · Async Click Worker · OpenAPI 3.1
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            {metrics && (
              <div
                className="hidden items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 text-xs font-medium text-emerald-700 dark:text-emerald-300 md:inline-flex"
                data-testid="runtime-telemetry-pill"
              >
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                <span className="font-mono">
                  {metrics.storage_driver} · {metrics.cache.driver}
                </span>
              </div>
            )}

            <a
              href="/docs"
              target="_blank"
              rel="noreferrer"
              className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-border bg-card px-3 text-xs font-medium text-foreground hover:bg-muted"
            >
              <FileCode2 className="h-3.5 w-3.5 text-muted-foreground" />
              <span className="hidden sm:inline">API Docs</span>
            </a>

            <Button
              variant="outline"
              size="icon"
              onClick={toggleTheme}
              aria-label="Toggle color theme"
              data-testid="theme-toggle"
              className="h-9 w-9"
            >
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </Button>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-6xl space-y-6 px-4 py-8 sm:px-6">
        {/* Shortener Composer */}
        <Card className="overflow-hidden">
          <CardHeader className="border-b border-border bg-muted/35 pb-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <CardTitle className="flex items-center gap-2 text-lg">
                  <Sparkles className="h-4 w-4 text-sky-600 dark:text-sky-400" />
                  Shorten a URL
                </CardTitle>
                <CardDescription>
                  Generates a collision-safe 7-char Base62 code via{' '}
                  <code className="rounded bg-muted px-1 py-0.5 text-xs">crypto/rand</code> or uses
                  your custom alias.
                </CardDescription>
              </div>
              <span className="font-mono text-xs text-muted-foreground">
                POST /api/v1/links
              </span>
            </div>
          </CardHeader>

          <CardContent className="pt-5">
            <form onSubmit={handleSubmit} className="space-y-4">
              <div className="flex flex-col gap-3 sm:flex-row">
                <div className="relative flex-1">
                  <input
                    type="url"
                    required
                    value={originalUrl}
                    onChange={(e) => setOriginalUrl(e.target.value)}
                    placeholder="https://go.dev/blog/..."
                    aria-label="Destination URL"
                    data-testid="input-original-url"
                    className="h-11 w-full rounded-lg border border-input bg-background px-3.5 text-sm placeholder:text-muted-foreground focus:border-ring focus:outline-none focus:ring-2 focus:ring-ring/25"
                  />
                </div>
                <Button
                  type="submit"
                  disabled={submitting}
                  data-testid="submit-shorten"
                  className="h-11 px-6"
                >
                  {submitting ? 'Shortening...' : 'Shorten URL'}
                </Button>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-muted-foreground">
                    Custom alias (optional)
                  </label>
                  <div className="flex h-9 items-center rounded-lg border border-input bg-background px-2.5 focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/25">
                    <span className="font-mono text-xs text-muted-foreground">/</span>
                    <input
                      type="text"
                      value={customAlias}
                      onChange={(e) => setCustomAlias(e.target.value)}
                      placeholder="my-launch"
                      maxLength={32}
                      data-testid="input-custom-alias"
                      className="w-full bg-transparent pl-1 font-mono text-xs focus:outline-none"
                    />
                  </div>
                </div>

                <div>
                  <label className="mb-1 block text-xs font-medium text-muted-foreground">
                    Label / Title (optional)
                  </label>
                  <input
                    type="text"
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    placeholder="Release notes"
                    maxLength={160}
                    data-testid="input-title"
                    className="h-9 w-full rounded-lg border border-input bg-background px-2.5 text-xs placeholder:text-muted-foreground focus:border-ring focus:outline-none focus:ring-2 focus:ring-ring/25"
                  />
                </div>

                <div>
                  <label className="mb-1 block text-xs font-medium text-muted-foreground">
                    Expiration
                  </label>
                  <select
                    value={expiresHours}
                    onChange={(e) => setExpiresHours(e.target.value)}
                    data-testid="select-expiry"
                    className="h-9 w-full rounded-lg border border-input bg-background px-2.5 text-xs focus:border-ring focus:outline-none focus:ring-2 focus:ring-ring/25"
                  >
                    {EXPIRY_OPTIONS.map((opt) => (
                      <option key={opt.label} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {formError && (
                <div
                  role="alert"
                  className="rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2.5 text-xs font-medium text-destructive"
                >
                  {formError}
                </div>
              )}
            </form>

            {justCreated && (
              <div
                data-testid="created-link-banner"
                className="mt-4 flex flex-col items-start justify-between gap-3 rounded-lg border border-sky-500/35 bg-sky-500/10 p-3.5 sm:flex-row sm:items-center"
              >
                <div className="min-w-0">
                  <div className="text-xs font-medium text-sky-700 dark:text-sky-300">
                    Ready to share
                  </div>
                  <a
                    href={justCreated.short_url}
                    target="_blank"
                    rel="noreferrer"
                    className="font-mono text-sm font-semibold text-foreground underline decoration-sky-500/50 underline-offset-4 hover:text-sky-600 dark:hover:text-sky-400 break-all"
                  >
                    {justCreated.short_url}
                  </a>
                </div>
                <div className="flex items-center gap-2">
                  <Button size="sm" variant="outline" onClick={() => void handleCopy(justCreated)}>
                    {copiedCode === justCreated.code ? (
                      <Check className="h-3.5 w-3.5 text-emerald-500" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                    Copy
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => setQrLink(justCreated)}>
                    <QrCode className="h-3.5 w-3.5" />
                    QR Code
                  </Button>
                </div>
              </div>
            )}
          </CardContent>
        </Card>

        {/* KPI Strip */}
        <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
          <Card>
            <CardContent className="p-4">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>Active Links</span>
                <Database className="h-4 w-4 text-sky-600 dark:text-sky-400" />
              </div>
              <div className="mt-2 flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums">{linksData.active_count}</span>
                <span className="text-xs text-muted-foreground">
                  / {linksData.total} total
                </span>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className="p-4">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>Total Redirects</span>
                <MousePointerClick className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
              </div>
              <div className="mt-2 text-2xl font-bold tabular-nums">
                {linksData.total_clicks.toLocaleString()}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className="p-4">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>Cache Hit Ratio</span>
                <Zap className="h-4 w-4 text-amber-500" />
              </div>
              <div className="mt-2 flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums">{cacheHitRate}</span>
                {metrics && (
                  <span className="font-mono text-[11px] text-muted-foreground">
                    {metrics.cache.hits}h / {metrics.cache.misses}m
                  </span>
                )}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className="p-4">
              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>Async Click Worker</span>
                <Activity className="h-4 w-4 text-sky-600 dark:text-sky-400" />
              </div>
              <div className="mt-2 flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums">
                  {metrics?.click_worker.flushed ?? 0}
                </span>
                <span className="text-xs text-muted-foreground">
                  flushed · {metrics?.click_worker.dropped ?? 0} dropped
                </span>
              </div>
            </CardContent>
          </Card>
        </div>

        {/* Links Table */}
        <Card>
          <CardHeader className="flex flex-col gap-3 border-b border-border pb-4 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <CardTitle>Managed Links</CardTitle>
              <CardDescription>
                Inspect 14-day click histograms, export SVG QR codes, or revoke links with instant
                cache eviction.
              </CardDescription>
            </div>
            <div className="flex items-center gap-2">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <input
                  type="search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder="Filter code, title, URL..."
                  data-testid="search-links"
                  className="h-9 w-56 rounded-lg border border-input bg-background pl-8 pr-3 text-xs placeholder:text-muted-foreground focus:border-ring focus:outline-none focus:ring-2 focus:ring-ring/25"
                />
              </div>
              <Button
                variant="outline"
                size="icon"
                onClick={() => void loadData(search)}
                aria-label="Refresh links"
                className="h-9 w-9"
              >
                <RefreshCw className="h-3.5 w-3.5" />
              </Button>
            </div>
          </CardHeader>

          <CardContent className="p-0">
            {loading ? (
              <div className="p-10 text-center text-sm text-muted-foreground">Loading links...</div>
            ) : linksData.items.length === 0 ? (
              <div className="p-10 text-center text-sm text-muted-foreground">
                No links found. Paste a URL above to create your first Base62 short link.
              </div>
            ) : (
              <div className="divide-y divide-border">
                {linksData.items.map((item) => {
                  const expiry = formatRelativeExpiry(item.expires_at);
                  return (
                    <div
                      key={item.code}
                      data-testid={`link-row-${item.code}`}
                      className="flex flex-col justify-between gap-3 px-5 py-4 transition-colors hover:bg-muted/35 md:flex-row md:items-center"
                    >
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <a
                            href={item.short_url}
                            target="_blank"
                            rel="noreferrer"
                            className="font-mono text-sm font-semibold text-sky-700 hover:underline dark:text-sky-400"
                          >
                            /{item.code}
                          </a>
                          {item.title && (
                            <span className="truncate text-sm font-medium text-foreground">
                              {item.title}
                            </span>
                          )}
                          <span
                            className={cn(
                              'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium',
                              expiry.expired
                                ? 'bg-destructive/15 text-destructive'
                                : item.expires_at
                                  ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
                            )}
                          >
                            <Clock className="h-3 w-3" />
                            {expiry.label}
                          </span>
                        </div>

                        <div className="flex items-center gap-3 text-xs text-muted-foreground">
                          <span className="truncate max-w-md">{item.original_url}</span>
                          <span className="hidden sm:inline">·</span>
                          <span className="hidden shrink-0 sm:inline">
                            Created {formatShortDate(item.created_at)}
                          </span>
                        </div>
                      </div>

                      <div className="flex items-center justify-between gap-4 md:justify-end">
                        <div className="flex items-center gap-1.5 rounded-md border border-border bg-muted/50 px-2.5 py-1 font-mono text-xs font-semibold tabular-nums">
                          <MousePointerClick className="h-3.5 w-3.5 text-muted-foreground" />
                          {item.clicks_count.toLocaleString()}
                        </div>

                        <div className="flex items-center gap-1">
                          <Button
                            variant="ghost"
                            size="icon"
                            title="Copy short URL"
                            onClick={() => void handleCopy(item)}
                          >
                            {copiedCode === item.code ? (
                              <Check className="h-4 w-4 text-emerald-500" />
                            ) : (
                              <Copy className="h-4 w-4" />
                            )}
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            title="Show QR Code"
                            data-testid={`btn-qr-${item.code}`}
                            onClick={() => setQrLink(item)}
                          >
                            <QrCode className="h-4 w-4" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            title="View click analytics"
                            data-testid={`btn-stats-${item.code}`}
                            onClick={() => setAnalyticsLink(item)}
                          >
                            <BarChart3 className="h-4 w-4" />
                          </Button>
                          <a
                            href={item.short_url}
                            target="_blank"
                            rel="noreferrer"
                            title="Open redirect"
                            className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted hover:text-foreground"
                          >
                            <ExternalLink className="h-4 w-4" />
                          </a>
                          <Button
                            variant="ghost"
                            size="icon"
                            title="Delete link"
                            data-testid={`btn-delete-${item.code}`}
                            onClick={() => setDeleteTarget(item)}
                            className="hover:text-destructive"
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>
      </main>

      <QRModal link={qrLink} onClose={() => setQrLink(null)} />
      <AnalyticsModal link={analyticsLink} onClose={() => setAnalyticsLink(null)} />

      <Dialog
        open={Boolean(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
        title="Delete short link?"
        description={
          deleteTarget
            ? `This permanently deletes /${deleteTarget.code} and evicts its cache entry immediately.`
            : undefined
        }
        className="max-w-md"
      >
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="outline" onClick={() => setDeleteTarget(null)} disabled={deleting}>
            Cancel
          </Button>
          <Button variant="destructive" onClick={handleConfirmDelete} disabled={deleting}>
            {deleting ? 'Deleting...' : 'Delete link'}
          </Button>
        </div>
      </Dialog>
    </div>
  );
}
