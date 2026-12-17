import {
  AppConfig,
  BinaryStatus,
  LocalNode,
  LocalTargetStatus,
  LogEntry,
  ParsedConnection,
  PublicProbeResult,
  TunnelStatus,
  VPSDeployRequest,
  VPSDeployState,
  VPSHealthResult,
  VPSInstallRequest,
  VPSInstallResult,
} from './types';

interface WailsAppAPI {
  GetConfig(): Promise<AppConfig>;
  SaveConfig(cfg: AppConfig): Promise<AppConfig>;
  GetCFBinaryStatus(): Promise<BinaryStatus>;
  DownloadCloudflared(): Promise<BinaryStatus>;
  StartTunnel(cfg: AppConfig): Promise<TunnelStatus>;
  StopTunnel(): Promise<TunnelStatus>;
  StartTunnelByID(cfg: AppConfig, tunnelId: string): Promise<TunnelStatus>;
  StopTunnelByID(tunnelId: string): Promise<TunnelStatus>;
  StartNode(cfg: AppConfig, nodeId: string): Promise<TunnelStatus>;
  StopNode(nodeId: string): Promise<TunnelStatus>;
  GetTunnelStatus(): Promise<TunnelStatus>;
  GetLogs(): Promise<LogEntry[]>;
  ClearLogs(): Promise<void>;
  GetLogFilePath(): Promise<string>;
  OpenLogDir(): Promise<void>;
  CheckLocalTarget(host: string, port: number): Promise<LocalTargetStatus>;
  CheckAllLocalTargets(nodes: LocalNode[]): Promise<Record<string, LocalTargetStatus>>;
  TestPublicEndpoint(publicUrl: string, provider: string, serverAddr: string, remotePort: number): Promise<PublicProbeResult>;
  ParseConnectionInput(raw: string): Promise<ParsedConnection>;
  BuildConnectionURI(cfg: AppConfig, includeSubdomain: boolean): Promise<string>;
  GenerateRandomToken(): Promise<string>;
  GenerateVPSInstallCommand(req: VPSInstallRequest): Promise<VPSInstallResult>;
  StartVPSDeploy(req: VPSDeployRequest): Promise<VPSDeployState>;
  CancelVPSDeploy(): Promise<void>;
  GetVPSDeployState(): Promise<VPSDeployState>;
  TestVPSConnection(cfg: AppConfig): Promise<VPSHealthResult>;
  SelectSSHKeyFile(): Promise<string>;
  OpenURL(url: string): Promise<void>;
  CopyText(text: string): Promise<void>;
  SetAlwaysOnTop(pinned: boolean): Promise<void>;
}

interface WailsRuntimeAPI {
  EventsOn(eventName: string, callback: (...data: unknown[]) => void): () => void;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppAPI;
      };
    };
    runtime?: WailsRuntimeAPI;
  }
}

function getApp(): WailsAppAPI | null {
  return window.go?.main?.App ?? null;
}

function getRuntime(): WailsRuntimeAPI | null {
  return window.runtime ?? null;
}

// --- Sidecar / Embed (HTTP + SSE) Runtime Bootstrap ---

let sessionToken = '';
let apiBaseOverride = '';
let embedFlag = false;

(function initEmbedParams() {
  if (typeof window === 'undefined') return;
  try {
    const url = new URL(window.location.href);
    const tok = url.searchParams.get('token');
    if (tok) {
      sessionToken = tok;
      url.searchParams.delete('token');
      // Remove token from address bar immediately while preserving other query params (e.g. embed=1)
      window.history.replaceState({}, '', url.toString());
    }
    const base = url.searchParams.get('apiBase');
    if (base) {
      apiBaseOverride = base.replace(/\/+$/, '');
    }
    embedFlag = url.searchParams.get('embed') === '1' || window.self !== window.top;
  } catch {
    // ignore URL parse errors in non-browser contexts
  }
})();

function apiURL(path: string): string {
  const base = apiBaseOverride || '/api/v1';
  return `${base}${path}`;
}

async function apiRequest<T>(
  path: string,
  options: { method?: string; body?: unknown } = {},
): Promise<T> {
  const headers: Record<string, string> = {};
  if (sessionToken) {
    headers['Authorization'] = `Bearer ${sessionToken}`;
  }
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  const resp = await fetch(apiURL(path), {
    method: options.method ?? 'GET',
    headers,
    credentials: 'include',
    body: options.body !== undefined ? JSON.stringify(options.body) : undefined,
  });

  const text = await resp.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = text;
    }
  }

  if (!resp.ok) {
    const errMsg =
      typeof parsed === 'object' && parsed !== null && 'error' in parsed
        ? String((parsed as { error: unknown }).error)
        : `请求失败 (HTTP ${resp.status})`;
    throw new Error(errMsg);
  }
  return parsed as T;
}

// Shared SSE EventSource client for HTTP Sidecar mode
const SSE_EVENT_NAMES = [
  'tunnel:status',
  'tunnel:log',
  'tunnel:url',
  'config:updated',
  'downloader:progress',
  'vps:state',
  'vps:log',
] as const;

type EventCallback = (payload: unknown) => void;
const sseListeners = new Map<string, Set<EventCallback>>();
let sseSource: EventSource | null = null;

function notifyParentHost(eventName: string, data: unknown) {
  if (typeof window === 'undefined' || window.parent === window) return;
  if (eventName === 'tunnel:status' || eventName === 'tunnel:url' || eventName === 'config:updated') {
    try {
      window.parent.postMessage({ source: 'tunnel-gui', event: eventName, data }, '*');
    } catch {
      // ignore cross-origin postMessage errors
    }
  }
}

function ensureSSEConnected() {
  if (sseSource || typeof EventSource === 'undefined') return;
  const qs = sessionToken ? `?token=${encodeURIComponent(sessionToken)}` : '';
  const es = new EventSource(apiURL(`/events${qs}`), { withCredentials: true });
  for (const evName of SSE_EVENT_NAMES) {
    es.addEventListener(evName, (ev: MessageEvent) => {
      let data: unknown = ev.data;
      try {
        data = JSON.parse(ev.data);
      } catch {
        // keep raw string
      }
      const set = sseListeners.get(evName);
      if (set) {
        set.forEach((cb) => cb(data));
      }
      notifyParentHost(evName, data);
    });
  }
  sseSource = es;
}

// Allow host page to query status or trigger start/stop via window.postMessage
if (typeof window !== 'undefined' && !getApp()) {
  window.addEventListener('message', async (ev: MessageEvent) => {
    const msg = ev.data;
    if (!msg || typeof msg !== 'object' || msg.target !== 'tunnel-gui') return;
    try {
      if (msg.action === 'getStatus') {
        const st = await apiRequest<TunnelStatus>('/status');
        notifyParentHost('tunnel:status', st);
      } else if (msg.action === 'start') {
        const st = await apiRequest<TunnelStatus>('/tunnels/start', { method: 'POST', body: msg.config });
        notifyParentHost('tunnel:status', st);
      } else if (msg.action === 'stop') {
        const st = await apiRequest<TunnelStatus>('/tunnels/stop', { method: 'POST' });
        notifyParentHost('tunnel:status', st);
      }
    } catch (err) {
      notifyParentHost('tunnel:error', String(err));
    }
  });
}

export const backend = {
  isWails(): boolean {
    return getApp() !== null;
  },

  isEmbedMode(): boolean {
    return !this.isWails() && embedFlag;
  },

  async getConfig(): Promise<AppConfig> {
    const app = getApp();
    if (app) return app.GetConfig();
    return apiRequest<AppConfig>('/config');
  },

  async saveConfig(cfg: AppConfig): Promise<AppConfig> {
    const app = getApp();
    if (app) return app.SaveConfig(cfg);
    return apiRequest<AppConfig>('/config', { method: 'PUT', body: cfg });
  },

  async getCFBinaryStatus(): Promise<BinaryStatus> {
    const app = getApp();
    if (app) return app.GetCFBinaryStatus();
    return apiRequest<BinaryStatus>('/cf/binary');
  },

  async downloadCloudflared(): Promise<BinaryStatus> {
    const app = getApp();
    if (app) return app.DownloadCloudflared();
    return apiRequest<BinaryStatus>('/cf/download', { method: 'POST' });
  },

  async startTunnel(cfg: AppConfig): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StartTunnel(cfg);
    return apiRequest<TunnelStatus>('/tunnels/start', { method: 'POST', body: cfg });
  },

  async stopTunnel(): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StopTunnel();
    return apiRequest<TunnelStatus>('/tunnels/stop', { method: 'POST' });
  },

  async startTunnelByID(cfg: AppConfig, tunnelId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StartTunnelByID(cfg, tunnelId);
    return apiRequest<TunnelStatus>(`/tunnels/${encodeURIComponent(tunnelId)}/start`, {
      method: 'POST',
      body: cfg,
    });
  },

  async stopTunnelByID(tunnelId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StopTunnelByID(tunnelId);
    return apiRequest<TunnelStatus>(`/tunnels/${encodeURIComponent(tunnelId)}/stop`, {
      method: 'POST',
    });
  },

  async startNode(cfg: AppConfig, nodeId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StartNode(cfg, nodeId);
    return apiRequest<TunnelStatus>(`/nodes/${encodeURIComponent(nodeId)}/start`, {
      method: 'POST',
      body: cfg,
    });
  },

  async stopNode(nodeId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StopNode(nodeId);
    return apiRequest<TunnelStatus>(`/nodes/${encodeURIComponent(nodeId)}/stop`, {
      method: 'POST',
    });
  },

  async getTunnelStatus(): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.GetTunnelStatus();
    return apiRequest<TunnelStatus>('/status');
  },

  async getLogs(): Promise<LogEntry[]> {
    const app = getApp();
    if (app) return app.GetLogs();
    return apiRequest<LogEntry[]>('/logs');
  },

  async clearLogs(): Promise<void> {
    const app = getApp();
    if (app) return app.ClearLogs();
    await apiRequest('/logs', { method: 'DELETE' });
  },

  async getLogFilePath(): Promise<string> {
    const app = getApp();
    if (app) return app.GetLogFilePath();
    const res = await apiRequest<{ path: string }>('/logs/path');
    return res.path ?? '';
  },

  async openLogDir(): Promise<void> {
    const app = getApp();
    if (app) return app.OpenLogDir();
    await apiRequest('/logs/open-dir', { method: 'POST' });
  },

  async checkLocalTarget(host: string, port: number): Promise<LocalTargetStatus> {
    const app = getApp();
    if (app) return app.CheckLocalTarget(host, port);
    return apiRequest<LocalTargetStatus>('/probe/local', { method: 'POST', body: { host, port } });
  },

  async checkAllLocalTargets(nodes: LocalNode[]): Promise<Record<string, LocalTargetStatus>> {
    const app = getApp();
    if (app) return app.CheckAllLocalTargets(nodes);
    return apiRequest<Record<string, LocalTargetStatus>>('/probe/local-batch', {
      method: 'POST',
      body: { nodes },
    });
  },

  async testPublicEndpoint(
    publicUrl: string,
    provider: string,
    serverAddr: string,
    remotePort: number,
  ): Promise<PublicProbeResult> {
    const app = getApp();
    if (app) return app.TestPublicEndpoint(publicUrl, provider, serverAddr, remotePort);
    return apiRequest<PublicProbeResult>('/probe/public', {
      method: 'POST',
      body: { publicUrl, provider, serverAddr, remotePort },
    });
  },

  async parseConnectionInput(raw: string): Promise<ParsedConnection> {
    const app = getApp();
    if (app) return app.ParseConnectionInput(raw);
    return apiRequest<ParsedConnection>('/utils/parse-connection', { method: 'POST', body: { raw } });
  },

  async buildConnectionURI(cfg: AppConfig, includeSubdomain = false): Promise<string> {
    const app = getApp();
    if (app) return app.BuildConnectionURI(cfg, includeSubdomain);
    const res = await apiRequest<{ uri: string }>('/utils/build-uri', {
      method: 'POST',
      body: { config: cfg, includeSubdomain },
    });
    return res.uri ?? '';
  },

  async generateRandomToken(): Promise<string> {
    const app = getApp();
    if (app) return app.GenerateRandomToken();
    const res = await apiRequest<{ token: string }>('/utils/random-token', { method: 'POST' });
    return res.token ?? '';
  },

  async generateVPSInstallCommand(req: VPSInstallRequest): Promise<VPSInstallResult> {
    const app = getApp();
    if (app) return app.GenerateVPSInstallCommand(req);
    return apiRequest<VPSInstallResult>('/vps/install-command', { method: 'POST', body: req });
  },

  async startVPSDeploy(req: VPSDeployRequest): Promise<VPSDeployState> {
    const app = getApp();
    if (app) return app.StartVPSDeploy(req);
    return apiRequest<VPSDeployState>('/vps/deploy/start', { method: 'POST', body: req });
  },

  async cancelVPSDeploy(): Promise<void> {
    const app = getApp();
    if (app) return app.CancelVPSDeploy();
    await apiRequest('/vps/deploy/cancel', { method: 'POST' });
  },

  async getVPSDeployState(): Promise<VPSDeployState> {
    const app = getApp();
    if (app) return app.GetVPSDeployState();
    return apiRequest<VPSDeployState>('/vps/deploy/state');
  },

  async testVPSConnection(cfg: AppConfig): Promise<VPSHealthResult> {
    const app = getApp();
    if (app) return app.TestVPSConnection(cfg);
    return apiRequest<VPSHealthResult>('/vps/test', { method: 'POST', body: cfg });
  },

  async selectSSHKeyFile(): Promise<string> {
    const app = getApp();
    if (app) return app.SelectSSHKeyFile();
    return '';
  },

  async openUrl(url: string): Promise<void> {
    const app = getApp();
    if (app) return app.OpenURL(url);
    window.open(url, '_blank', 'noopener,noreferrer');
  },

  async copyText(text: string): Promise<void> {
    const app = getApp();
    if (app) return app.CopyText(text);
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(text);
    }
  },

  async setAlwaysOnTop(pinned: boolean): Promise<void> {
    const app = getApp();
    if (app) return app.SetAlwaysOnTop(pinned);
  },

  onEvent<T>(eventName: string, cb: (payload: T) => void): () => void {
    const rt = getRuntime();
    if (rt) {
      return rt.EventsOn(eventName, (data: unknown) => {
        cb(data as T);
      });
    }
    ensureSSEConnected();
    let set = sseListeners.get(eventName);
    if (!set) {
      set = new Set();
      sseListeners.set(eventName, set);
    }
    const wrapped: EventCallback = (payload) => cb(payload as T);
    set.add(wrapped);
    return () => {
      set?.delete(wrapped);
    };
  },
};
