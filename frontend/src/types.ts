export type TunnelProvider = 'cf-quick' | 'cf-zt' | 'frp-https' | 'frp-tcp';
export type ViewMode = 'topology' | 'port' | 'list';
export type TargetScheme = 'http' | 'https';
export type FRPProtocol = 'tcp' | 'quic' | 'wss';
export type CFProtocol = 'auto' | 'http2' | 'quic';
export type TunnelState = 'stopped' | 'starting' | 'running' | 'error';

export interface TunnelProfile {
  id: string;
  name: string;
  provider: TunnelProvider;

  // FRP / VPS
  serverAddr: string;
  serverPort: number;
  baseDomain: string;
  token: string;
  protocol: FRPProtocol;
  useCompression: boolean;

  // Cloudflare
  cfToken: string;
  cfProtocol: CFProtocol;
  cfNoTlsVerify: boolean;
  cfExtraArgs: string;
}

export interface LocalNode {
  id: string;
  tunnelId: string;
  name: string;
  host: string;
  port: number;
  scheme: TargetScheme;
  enabled: boolean;
  subdomain: string;
  remotePort: number;
  pathSuffix: string;
  publicHint: string;
}

export interface AppConfig {
  provider: TunnelProvider;
  viewMode: ViewMode;
  hasGuided: boolean;
  tunnels: TunnelProfile[];
  nodes: LocalNode[];

  // FRP / VPS
  serverAddr: string;
  serverPort: number;
  baseDomain: string;
  token: string;
  subdomain: string;
  protocol: FRPProtocol;
  useCompression: boolean;

  // Cloudflare
  cfToken: string;
  cfProtocol: CFProtocol;
  cfNoTlsVerify: boolean;
  cfExtraArgs: string;

  // Common
  rewriteHostHeader: boolean;
  precheckLocalPort: boolean;
  minimizeToTray: boolean;
  minimizeToTrayInit?: boolean;
  autoStart: boolean;
}

export interface ErrorHint {
  code: string;
  segment: 'local' | 'tunnel' | 'remote';
  title: string;
  detail: string;
  quickFix?: string;
  docTitle?: string;
  docUrl?: string;
}

export interface NodeStatus {
  nodeId: string;
  state: TunnelState;
  publicUrl: string;
  subdomain?: string;
  remotePort?: number;
  reconnectCount?: number;
  error?: string;
  errorHint?: ErrorHint | null;
}

export interface TunnelRuntimeStatus {
  tunnelId: string;
  provider: TunnelProvider;
  state: TunnelState;
  startedAt: number;
  activeProtocol?: string;
  tunBypassed?: boolean;
  reconnectCount?: number;
  error?: string;
  errorHint?: ErrorHint | null;
}

export interface TunnelStatus {
  state: TunnelState;
  provider: TunnelProvider;
  publicUrl: string;
  startedAt: number;
  error: string;
  errorHint?: ErrorHint | null;
  tunnels: Record<string, TunnelRuntimeStatus>;
  nodes: Record<string, NodeStatus>;
}

export interface LogEntry {
  timestamp: string;
  tunnelId?: string;
  stream: 'frpc' | 'cloudflared' | 'system' | string;
  line: string;
}

export interface LocalTargetStatus {
  host: string;
  port: number;
  reachable: boolean;
  latencyMs: number;
  error: string;
}

export interface PublicProbeResult {
  ok: boolean;
  statusCode: number;
  latencyMs: number;
  summary: string;
  advice?: string;
}

export interface BinaryStatus {
  installed: boolean;
  path: string;
  version: string;
  source: string;
  downloadDir: string;
}

export interface DownloadProgress {
  status: 'downloading' | 'done' | 'error' | string;
  downloaded: number;
  total: number;
  percent: number;
  message: string;
}

export interface ParsedConnection {
  serverAddr: string;
  serverPort: number;
  baseDomain: string;
  token: string;
  subdomain: string;
  protocol: string;
  source: string;
}

export interface VPSInstallRequest {
  baseDomain: string;
  serverHost: string;
  frpPort: number;
  token: string;
  email: string;
}

export interface VPSInstallResult {
  baseDomain: string;
  serverHost: string;
  frpPort: number;
  token: string;
  oneLineCmd: string;
  scriptCmd: string;
  connectionUri: string;
}

export type SSHAuthType = 'password' | 'key';
export type DeployStepStatus = 'pending' | 'running' | 'done' | 'warning' | 'error';

export interface VPSDeployRequest {
  host: string;
  sshPort: number;
  sshUser: string;
  authType: SSHAuthType;
  password: string;
  privateKey: string;
  keyPath: string;
  passphrase: string;
  baseDomain: string;
  frpPort: number;
  token: string;
  email: string;
}

export interface VPSDeployStep {
  id: string;
  title: string;
  status: DeployStepStatus;
  summary: string;
  startedAt: number;
  finishedAt: number;
  logs: string[];
}

export interface VPSDeployState {
  seq: number;
  running: boolean;
  completed: boolean;
  success: boolean;
  activeStepId: string;
  steps: VPSDeployStep[];
  error: string;
  baseDomain: string;
  serverAddr: string;
  frpPort: number;
  token: string;
  connectionUri: string;
  dnsReady: boolean;
  dnsMessage: string;
}

export interface VPSDeployLogEvent {
  stepId: string;
  line: string;
}

export interface VPSHealthResult {
  ok: boolean;
  tcpReady: boolean;
  authReady: boolean;
  dnsReady: boolean;
  summary: string;
  dnsMessage: string;
}

export interface ProviderMeta {
  id: TunnelProvider;
  shortName: string;
  name: string;
  engineGroup: 'Cloudflare' | 'FRP';
  tagline: string;
  needsDomain: boolean;
  needsVPS: boolean;
  badgeColor: string;
}

export const PROVIDER_LIST: ProviderMeta[] = [
  {
    id: 'cf-quick',
    shortName: 'CF Quick',
    name: 'Cloudflare 快速隧道',
    engineGroup: 'Cloudflare',
    tagline: '免账号免服务器，秒出 https://*.trycloudflare.com',
    needsDomain: false,
    needsVPS: false,
    badgeColor: 'text-amber-300 bg-amber-500/15 border-amber-500/30',
  },
  {
    id: 'cf-zt',
    shortName: 'CF Zero Trust',
    name: 'Cloudflare 固定域名',
    engineGroup: 'Cloudflare',
    tagline: '有域名无服务器，填 Token 绑定固定 HTTPS 域名',
    needsDomain: true,
    needsVPS: false,
    badgeColor: 'text-orange-300 bg-orange-500/15 border-orange-500/30',
  },
  {
    id: 'frp-https',
    shortName: 'FRP · HTTPS',
    name: '自建 FRP + 自动 HTTPS',
    engineGroup: 'FRP',
    tagline: '有 VPS + 域名，国内直连低延迟，单连接多子域',
    needsDomain: true,
    needsVPS: true,
    badgeColor: 'text-sky-300 bg-sky-500/15 border-sky-500/30',
  },
  {
    id: 'frp-tcp',
    shortName: 'FRP · TCP',
    name: '自建 FRP 端口直连',
    engineGroup: 'FRP',
    tagline: '有 VPS 无域名，直接通过 VPS IP:端口 穿透暴露',
    needsDomain: false,
    needsVPS: true,
    badgeColor: 'text-indigo-300 bg-indigo-500/15 border-indigo-500/30',
  },
];

export function getProviderMeta(id: TunnelProvider): ProviderMeta {
  return PROVIDER_LIST.find((p) => p.id === id) ?? PROVIDER_LIST[0];
}

export const DEFAULT_CONFIG: AppConfig = {
  provider: 'cf-quick',
  viewMode: 'topology',
  hasGuided: false,
  tunnels: [
    {
      id: 'tun-1',
      name: 'CF 快速隧道',
      provider: 'cf-quick',
      serverAddr: '',
      serverPort: 7000,
      baseDomain: '',
      token: '',
      protocol: 'tcp',
      useCompression: false,
      cfToken: '',
      cfProtocol: 'http2',
      cfNoTlsVerify: false,
      cfExtraArgs: '',
    },
  ],
  nodes: [
    {
      id: 'node-1',
      tunnelId: 'tun-1',
      name: '默认服务',
      host: '127.0.0.1',
      port: 8787,
      scheme: 'http',
      enabled: true,
      subdomain: '',
      remotePort: 0,
      pathSuffix: '',
      publicHint: '',
    },
  ],
  serverAddr: '',
  serverPort: 7000,
  baseDomain: '',
  token: '',
  subdomain: '',
  protocol: 'tcp',
  useCompression: false,
  cfToken: '',
  cfProtocol: 'http2',
  cfNoTlsVerify: false,
  cfExtraArgs: '',
  rewriteHostHeader: true,
  precheckLocalPort: true,
  minimizeToTray: true,
  minimizeToTrayInit: true,
  autoStart: false,
};
