export interface LinkItem {
  id: number;
  code: string;
  original_url: string;
  short_url: string;
  title?: string;
  clicks_count: number;
  expires_at: string | null;
  created_at: string;
  last_click_at: string | null;
}

export interface ListLinksResponse {
  items: LinkItem[];
  total: number;
  active_count: number;
  expired_count: number;
  total_clicks: number;
}

export interface DailyClick {
  date: string;
  clicks: number;
}

export interface ReferrerStat {
  source: string;
  clicks: number;
}

export interface LinkStatsResponse {
  link: LinkItem;
  daily_clicks: DailyClick[];
  top_referrers: ReferrerStat[];
}

export interface MetricsResponse {
  storage_driver: string;
  cache: {
    driver: string;
    hits: number;
    misses: number;
    hit_rate: number;
  };
  click_worker: {
    enqueued: number;
    flushed: number;
    dropped: number;
    flush_errors: number;
    queue_depth: number;
  };
  redirects_total: number;
  created_total: number;
  uptime_seconds: number;
}

export interface CreateLinkPayload {
  original_url: string;
  custom_alias?: string;
  title?: string;
  expires_in_hours?: number;
}

interface APIErrorBody {
  error?: {
    code?: string;
    message?: string;
    request_id?: string;
  };
}

export class APIError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      Accept: 'application/json',
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...init?.headers,
    },
  });

  if (!res.ok) {
    let body: APIErrorBody | null = null;
    try {
      body = (await res.json()) as APIErrorBody;
    } catch {
      body = null;
    }
    throw new APIError(
      res.status,
      body?.error?.code ?? 'http_error',
      body?.error?.message ?? `Request failed with status ${res.status}`,
    );
  }

  if (res.status === 204) {
    return undefined as T;
  }
  return (await res.json()) as T;
}

export const api = {
  listLinks(search = ''): Promise<ListLinksResponse> {
    const params = new URLSearchParams({ limit: '50' });
    if (search.trim()) params.set('q', search.trim());
    return request<ListLinksResponse>(`/api/v1/links?${params.toString()}`);
  },

  createLink(payload: CreateLinkPayload): Promise<LinkItem> {
    return request<LinkItem>('/api/v1/links', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  deleteLink(code: string): Promise<void> {
    return request<void>(`/api/v1/links/${encodeURIComponent(code)}`, {
      method: 'DELETE',
    });
  },

  getStats(code: string, days = 14): Promise<LinkStatsResponse> {
    return request<LinkStatsResponse>(`/api/v1/links/${encodeURIComponent(code)}/stats?days=${days}`);
  },

  getMetrics(): Promise<MetricsResponse> {
    return request<MetricsResponse>('/api/v1/metrics');
  },

  qrURL(code: string): string {
    return `/api/v1/links/${encodeURIComponent(code)}/qr`;
  },
};
