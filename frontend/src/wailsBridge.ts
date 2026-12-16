import {
  AppConfig,
  BinaryStatus,
  DEFAULT_CONFIG,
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

let mockConfig: AppConfig = { ...DEFAULT_CONFIG };
let mockStatus: TunnelStatus = {
  state: 'stopped',
  provider: 'cf-quick',
  publicUrl: '',
  startedAt: 0,
  error: '',
  errorHint: null,
  tunnels: {},
  nodes: {},
};

export const backend = {
  isWails(): boolean {
    return getApp() !== null;
  },

  async getConfig(): Promise<AppConfig> {
    const app = getApp();
    if (app) return app.GetConfig();
    return { ...mockConfig };
  },

  async saveConfig(cfg: AppConfig): Promise<AppConfig> {
    const app = getApp();
    if (app) return app.SaveConfig(cfg);
    mockConfig = { ...cfg };
    return mockConfig;
  },

  async getCFBinaryStatus(): Promise<BinaryStatus> {
    const app = getApp();
    if (app) return app.GetCFBinaryStatus();
    return {
      installed: true,
      path: '/usr/local/bin/cloudflared',
      version: '2025.2.0 (preview)',
      source: 'PATH',
      downloadDir: '~/Library/Caches/tunnel-gui/bin',
    };
  },

  async downloadCloudflared(): Promise<BinaryStatus> {
    const app = getApp();
    if (app) return app.DownloadCloudflared();
    return {
      installed: true,
      path: '/usr/local/bin/cloudflared',
      version: '2025.2.0',
      source: 'local',
      downloadDir: '~/Library/Caches/tunnel-gui/bin',
    };
  },

  async startTunnel(cfg: AppConfig): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StartTunnel(cfg);
    mockConfig = { ...cfg };
    const nodes: Record<string, TunnelStatus['nodes'][string]> = {};
    for (const n of cfg.nodes) {
      if (n.enabled) {
        nodes[n.id] = {
          nodeId: n.id,
          state: 'running',
          publicUrl:
            cfg.provider === 'cf-quick'
              ? `https://demo-${n.port}.trycloudflare.com`
              : cfg.provider === 'frp-tcp'
                ? `http://${cfg.serverAddr || '1.2.3.4'}:${n.remotePort || n.port}`
                : `https://${n.subdomain || 'q-demo'}.${cfg.baseDomain || 'example.com'}`,
        };
      }
    }
    mockStatus = {
      state: 'running',
      provider: cfg.provider,
      publicUrl: Object.values(nodes)[0]?.publicUrl ?? '',
      startedAt: Date.now(),
      error: '',
      errorHint: null,
      tunnels: Object.fromEntries(
        cfg.tunnels.map((t) => [
          t.id,
          { tunnelId: t.id, provider: t.provider, state: 'running', startedAt: Date.now() },
        ]),
      ),
      nodes,
    };
    return mockStatus;
  },

  async stopTunnel(): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StopTunnel();
    mockStatus = {
      state: 'stopped',
      provider: mockConfig.provider,
      publicUrl: '',
      startedAt: 0,
      error: '',
      errorHint: null,
      tunnels: {},
      nodes: {},
    };
    return mockStatus;
  },

  async startTunnelByID(cfg: AppConfig, tunnelId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StartTunnelByID(cfg, tunnelId);
    const tun = cfg.tunnels.find((t) => t.id === tunnelId);
    if (!tun) return mockStatus;
    mockConfig = { ...cfg };
    const nextNodes = { ...mockStatus.nodes };
    for (const n of cfg.nodes) {
      if (n.tunnelId === tunnelId && n.enabled) {
        nextNodes[n.id] = {
          nodeId: n.id,
          state: 'running',
          publicUrl:
            tun.provider === 'cf-quick'
              ? `https://demo-${n.port}.trycloudflare.com`
              : `https://${n.subdomain || 'q-demo'}.${tun.baseDomain || 'example.com'}`,
        };
      }
    }
    mockStatus = {
      ...mockStatus,
      state: 'running',
      startedAt: mockStatus.startedAt || Date.now(),
      tunnels: {
        ...mockStatus.tunnels,
        [tunnelId]: { tunnelId, provider: tun.provider, state: 'running', startedAt: Date.now() },
      },
      nodes: nextNodes,
    };
    return mockStatus;
  },

  async stopTunnelByID(tunnelId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StopTunnelByID(tunnelId);
    const nextTunnels = { ...mockStatus.tunnels };
    nextTunnels[tunnelId] = {
      tunnelId,
      provider: nextTunnels[tunnelId]?.provider || 'cf-quick',
      state: 'stopped',
      startedAt: 0,
    };
    const anyRunning = Object.values(nextTunnels).some((t) => t.state === 'running');
    mockStatus = {
      ...mockStatus,
      state: anyRunning ? 'running' : 'stopped',
      tunnels: nextTunnels,
    };
    return mockStatus;
  },

  async startNode(cfg: AppConfig, nodeId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StartNode(cfg, nodeId);
    const node = cfg.nodes.find((n) => n.id === nodeId);
    if (!node) return mockStatus;
    mockConfig = { ...cfg };
    mockStatus = {
      ...mockStatus,
      state: 'running',
      provider: cfg.provider,
      startedAt: mockStatus.startedAt || Date.now(),
      nodes: {
        ...mockStatus.nodes,
        [nodeId]: {
          nodeId,
          state: 'running',
          publicUrl:
            cfg.provider === 'cf-quick'
              ? `https://demo-${node.port}.trycloudflare.com`
              : `https://${node.subdomain || 'q-demo'}.${cfg.baseDomain || 'example.com'}`,
        },
      },
    };
    return mockStatus;
  },

  async stopNode(nodeId: string): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.StopNode(nodeId);
    const nextNodes = { ...mockStatus.nodes };
    nextNodes[nodeId] = { nodeId, state: 'stopped', publicUrl: '' };
    const anyRunning = Object.values(nextNodes).some((n) => n.state === 'running');
    mockStatus = {
      ...mockStatus,
      state: anyRunning ? 'running' : 'stopped',
      startedAt: anyRunning ? mockStatus.startedAt : 0,
      nodes: nextNodes,
    };
    return mockStatus;
  },

  async getTunnelStatus(): Promise<TunnelStatus> {
    const app = getApp();
    if (app) return app.GetTunnelStatus();
    return mockStatus;
  },

  async getLogs(): Promise<LogEntry[]> {
    const app = getApp();
    if (app) return app.GetLogs();
    return [];
  },

  async clearLogs(): Promise<void> {
    const app = getApp();
    if (app) return app.ClearLogs();
  },

  async getLogFilePath(): Promise<string> {
    const app = getApp();
    if (app) return app.GetLogFilePath();
    return '';
  },

  async openLogDir(): Promise<void> {
    const app = getApp();
    if (app) return app.OpenLogDir();
  },

  async checkLocalTarget(host: string, port: number): Promise<LocalTargetStatus> {
    const app = getApp();
    if (app) return app.CheckLocalTarget(host, port);
    return { host, port, reachable: true, latencyMs: 1, error: '' };
  },

  async checkAllLocalTargets(nodes: LocalNode[]): Promise<Record<string, LocalTargetStatus>> {
    const app = getApp();
    if (app) return app.CheckAllLocalTargets(nodes);
    const out: Record<string, LocalTargetStatus> = {};
    for (const n of nodes) {
      out[n.id] = { host: n.host, port: n.port, reachable: true, latencyMs: 1, error: '' };
    }
    return out;
  },

  async testPublicEndpoint(
    publicUrl: string,
    provider: string,
    serverAddr: string,
    remotePort: number,
  ): Promise<PublicProbeResult> {
    const app = getApp();
    if (app) return app.TestPublicEndpoint(publicUrl, provider, serverAddr, remotePort);
    return { ok: true, statusCode: 200, latencyMs: 35, summary: '✓ 预览模拟公网可达 (35ms)' };
  },

  async parseConnectionInput(raw: string): Promise<ParsedConnection> {
    const app = getApp();
    if (app) return app.ParseConnectionInput(raw);
    throw new Error('仅在桌面端支持解析连接串');
  },

  async buildConnectionURI(cfg: AppConfig, includeSubdomain = false): Promise<string> {
    const app = getApp();
    if (app) return app.BuildConnectionURI(cfg, includeSubdomain);
    return '';
  },

  async generateRandomToken(): Promise<string> {
    const app = getApp();
    if (app) return app.GenerateRandomToken();
    return 'demo0123456789abcdef0123456789ab';
  },

  async generateVPSInstallCommand(req: VPSInstallRequest): Promise<VPSInstallResult> {
    const app = getApp();
    if (app) return app.GenerateVPSInstallCommand(req);
    throw new Error('仅在桌面端支持生成 VPS 安装命令');
  },

  async startVPSDeploy(req: VPSDeployRequest): Promise<VPSDeployState> {
    const app = getApp();
    if (app) return app.StartVPSDeploy(req);
    throw new Error('仅在桌面端支持一键 SSH 部署');
  },

  async cancelVPSDeploy(): Promise<void> {
    const app = getApp();
    if (app) return app.CancelVPSDeploy();
  },

  async getVPSDeployState(): Promise<VPSDeployState> {
    const app = getApp();
    if (app) return app.GetVPSDeployState();
    return {
      seq: 0,
      running: false,
      completed: false,
      success: false,
      activeStepId: '',
      steps: [],
      error: '',
      baseDomain: '',
      serverAddr: '',
      frpPort: 7000,
      token: '',
      connectionUri: '',
      dnsReady: false,
      dnsMessage: '',
    };
  },

  async testVPSConnection(cfg: AppConfig): Promise<VPSHealthResult> {
    const app = getApp();
    if (app) return app.TestVPSConnection(cfg);
    return {
      ok: true,
      tcpReady: true,
      authReady: true,
      dnsReady: true,
      summary: '预览模式模拟通过',
      dnsMessage: 'preview',
    };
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
    if (!rt) return () => {};
    return rt.EventsOn(eventName, (data: unknown) => {
      cb(data as T);
    });
  },
};
