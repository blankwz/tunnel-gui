import React, { useEffect, useRef, useState } from 'react';
import {
  AppConfig,
  SSHAuthType,
  VPSDeployLogEvent,
  VPSDeployState,
  VPSDeployStep,
  VPSHealthResult,
  VPSInstallResult,
} from './types';
import { backend } from './wailsBridge';

export type VPSModalTab = 'connect' | 'install';

interface VPSModalProps {
  open: boolean;
  initialTab: VPSModalTab;
  config: AppConfig;
  isActive: boolean;
  onClose: () => void;
  onApplyConfig: (patch: Partial<AppConfig>) => Promise<void>;
}

function formatStepElapsed(step: VPSDeployStep): string {
  if (!step.startedAt || !step.finishedAt || step.finishedAt < step.startedAt) {
    return '';
  }
  const sec = (step.finishedAt - step.startedAt) / 1000;
  return sec < 10 ? `${sec.toFixed(1)}s` : `${Math.round(sec)}s`;
}

function StepStatusIcon({ status }: { status: VPSDeployStep['status'] }) {
  switch (status) {
    case 'running':
      return (
        <span className="w-4 h-4 rounded-full border-2 border-sky-400/30 border-t-sky-400 animate-spin shrink-0" />
      );
    case 'done':
      return (
        <span className="w-4 h-4 rounded-full bg-emerald-500/20 text-emerald-400 flex items-center justify-center text-[10px] font-bold shrink-0">
          ✓
        </span>
      );
    case 'warning':
      return (
        <span className="w-4 h-4 rounded-full bg-amber-500/20 text-amber-300 flex items-center justify-center text-[10px] font-bold shrink-0">
          !
        </span>
      );
    case 'error':
      return (
        <span className="w-4 h-4 rounded-full bg-rose-500/25 text-rose-300 flex items-center justify-center text-[10px] font-bold shrink-0">
          ✗
        </span>
      );
    default:
      return (
        <span className="w-4 h-4 rounded-full border border-slate-700 bg-slate-900 shrink-0" />
      );
  }
}

export default function VPSModal({
  open,
  initialTab,
  config,
  isActive,
  onClose,
  onApplyConfig,
}: VPSModalProps) {
  const [tab, setTab] = useState<VPSModalTab>(initialTab);

  // Shared / Connect tab state
  const [baseDomain, setBaseDomain] = useState(config.baseDomain);
  const [serverAddr, setServerAddr] = useState(config.serverAddr);
  const [serverPort, setServerPort] = useState(String(config.serverPort || 7000));
  const [token, setToken] = useState(config.token);
  const [subdomain, setSubdomain] = useState(config.subdomain);
  const [showToken, setShowToken] = useState(false);
  const [pasteInput, setPasteInput] = useState('');
  const [parseFeedback, setParseFeedback] = useState('');
  const [copiedURI, setCopiedURI] = useState(false);
  const [testingHealth, setTestingHealth] = useState(false);
  const [healthResult, setHealthResult] = useState<VPSHealthResult | null>(null);

  // One-click SSH Auto-Deploy form state (credentials never persisted)
  const [sshHost, setSshHost] = useState(config.serverAddr);
  const [sshPort, setSshPort] = useState('22');
  const [sshUser, setSshUser] = useState('root');
  const [authType, setAuthType] = useState<SSHAuthType>('password');
  const [sshPassword, setSshPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [keyPath, setKeyPath] = useState('');
  const [privateKey, setPrivateKey] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const [email, setEmail] = useState('');
  const [advancedDeployOpen, setAdvancedDeployOpen] = useState(false);

  // Live deploy state & accordion control
  const [deployState, setDeployState] = useState<VPSDeployState | null>(null);
  const [showProgressView, setShowProgressView] = useState(false);
  const [expandedStepId, setExpandedStepId] = useState<string | null>(null);
  const lastActiveStepRef = useRef<string>('');
  const activeLogEndRef = useRef<HTMLDivElement | null>(null);
  const wasOpenRef = useRef(false);

  // Optional manual fallback command
  const [manualResult, setManualResult] = useState<VPSInstallResult | null>(null);
  const [copiedCmd, setCopiedCmd] = useState(false);

  const [modalError, setModalError] = useState('');

  // Reset form fields ONLY when modal transitions closed -> open (never mid-deploy on config:updated)
  useEffect(() => {
    if (!open) {
      wasOpenRef.current = false;
      return;
    }
    if (wasOpenRef.current) return;
    wasOpenRef.current = true;

    setTab(initialTab);
    setBaseDomain(config.baseDomain);
    setServerAddr(config.serverAddr);
    setSshHost((prev) => prev || config.serverAddr);
    setServerPort(String(config.serverPort || 7000));
    setToken(config.token);
    setSubdomain(config.subdomain);
    setPasteInput('');
    setParseFeedback('');
    setModalError('');
    setManualResult(null);
    setHealthResult(null);

    backend
      .getVPSDeployState()
      .then((st) => {
        if (st && (st.running || st.completed)) {
          setDeployState(st);
          if (st.running) {
            setShowProgressView(true);
            setExpandedStepId(st.activeStepId || null);
            lastActiveStepRef.current = st.activeStepId || '';
          }
        }
      })
      .catch(() => {});
  }, [open, initialTab, config]);

  // Subscribe to real-time deploy state & step log events while modal is open
  useEffect(() => {
    if (!open) return;

    const offState = backend.onEvent<VPSDeployState>('vps:deploy:state', (st) => {
      setDeployState((prev) => {
        if (prev && st.seq && prev.seq && st.seq < prev.seq) return prev;
        return st;
      });
      if (st.activeStepId && st.activeStepId !== lastActiveStepRef.current) {
        // Auto-collapse previous step and auto-expand the newly active step
        lastActiveStepRef.current = st.activeStepId;
        setExpandedStepId(st.activeStepId);
      }
      if (st.completed && st.success && st.token) {
        setToken(st.token);
        setBaseDomain(st.baseDomain);
        setServerAddr(st.serverAddr);
        setServerPort(String(st.frpPort));
      }
    });

    const offLog = backend.onEvent<VPSDeployLogEvent>('vps:deploy:log', (ev) => {
      setDeployState((prev) => {
        if (!prev) return prev;
        return {
          ...prev,
          steps: (prev.steps ?? []).map((s) =>
            s.id === ev.stepId
              ? { ...s, logs: [...(s.logs ?? []), ev.line].slice(-250) }
              : s
          ),
        };
      });
    });

    return () => {
      offState();
      offLog();
    };
  }, [open]);

  // Smoothly scroll expanded active step logs to the bottom
  useEffect(() => {
    if (showProgressView && expandedStepId) {
      activeLogEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [deployState, expandedStepId, showProgressView]);

  if (!open) return null;

  const parsePort = (raw: string, fallback: number) => {
    const p = parseInt(raw, 10);
    return Number.isNaN(p) || p < 1 || p > 65535 ? fallback : p;
  };

  const handlePasteImport = async (raw: string) => {
    setPasteInput(raw);
    setModalError('');
    setParseFeedback('');
    if (!raw.trim()) return;
    try {
      const parsed = await backend.parseConnectionInput(raw);
      if (parsed.baseDomain) setBaseDomain(parsed.baseDomain);
      if (parsed.serverAddr) setServerAddr(parsed.serverAddr);
      if (parsed.serverPort > 0) setServerPort(String(parsed.serverPort));
      if (parsed.token) setToken(parsed.token);
      if (parsed.subdomain) setSubdomain(parsed.subdomain);
      setParseFeedback('✓ 已自动提取连接参数');
    } catch (err) {
      setModalError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleRandomToken = async () => {
    setModalError('');
    try {
      const tok = await backend.generateRandomToken();
      setToken(tok);
    } catch (err) {
      setModalError(String(err));
    }
  };

  const handleSaveConnect = async () => {
    setModalError('');
    const cleanDomain = baseDomain.trim();
    const cleanAddr = serverAddr.trim() || cleanDomain;
    const cleanToken = token.trim();
    if (!cleanDomain) {
      setModalError('请填写基础域名（例如 t.example.com）');
      return;
    }
    if (!cleanToken) {
      setModalError('请填写认证 Token');
      return;
    }

    const patch: Partial<AppConfig> = {
      baseDomain: cleanDomain,
      serverAddr: cleanAddr,
      serverPort: parsePort(serverPort, 7000),
      token: cleanToken,
    };
    if (subdomain.trim()) {
      patch.subdomain = subdomain.trim();
    }
    await onApplyConfig(patch);
    onClose();
  };

  const handleCopyURI = async (overrideUri?: string) => {
    let uri = overrideUri || '';
    if (!uri) {
      const tempCfg: AppConfig = {
        ...config,
        baseDomain: baseDomain.trim(),
        serverAddr: serverAddr.trim() || baseDomain.trim(),
        serverPort: parsePort(serverPort, 7000),
        token: token.trim(),
        subdomain: subdomain.trim(),
      };
      uri = await backend.buildConnectionURI(tempCfg, Boolean(subdomain.trim()));
    }
    if (!uri) {
      setModalError('请先填写完整的基础域名和 Token');
      return;
    }
    await backend.copyText(uri);
    setCopiedURI(true);
    setTimeout(() => setCopiedURI(false), 1600);
  };

  const handleTestVPSHealth = async () => {
    setModalError('');
    setHealthResult(null);
    setTestingHealth(true);
    try {
      const res = await backend.testVPSConnection({
        ...config,
        baseDomain: baseDomain.trim(),
        serverAddr: serverAddr.trim() || baseDomain.trim(),
        serverPort: parsePort(serverPort, 7000),
        token: token.trim(),
      });
      setHealthResult(res);
    } catch (err) {
      setModalError(err instanceof Error ? err.message : String(err));
    } finally {
      setTestingHealth(false);
    }
  };

  const handlePickKeyFile = async () => {
    try {
      const chosen = await backend.selectSSHKeyFile();
      if (chosen) {
        setKeyPath(chosen);
        setPrivateKey('');
      }
    } catch (err) {
      setModalError(String(err));
    }
  };

  const handleStartAutoDeploy = async () => {
    setModalError('');
    setManualResult(null);
    lastActiveStepRef.current = '';
    try {
      const initial = await backend.startVPSDeploy({
        host: sshHost.trim(),
        sshPort: parsePort(sshPort, 22),
        sshUser: sshUser.trim() || 'root',
        authType,
        password: sshPassword,
        privateKey,
        keyPath: keyPath.trim(),
        passphrase,
        baseDomain: baseDomain.trim(),
        frpPort: parsePort(serverPort, 7000),
        token: token.trim(),
        email: email.trim(),
      });
      setDeployState((prev) => {
        if (prev && initial.seq && prev.seq && initial.seq < prev.seq) return prev;
        return initial;
      });
      setShowProgressView(true);
      if (!lastActiveStepRef.current) {
        setExpandedStepId(initial.activeStepId || 'connect');
        lastActiveStepRef.current = initial.activeStepId || 'connect';
      }
    } catch (err) {
      setModalError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleCancelDeploy = async () => {
    await backend.cancelVPSDeploy();
  };

  const handleGenerateManualCmd = async () => {
    setModalError('');
    try {
      const res = await backend.generateVPSInstallCommand({
        baseDomain: baseDomain.trim(),
        serverHost: sshHost.trim(),
        frpPort: parsePort(serverPort, 7000),
        token: token.trim(),
        email: email.trim(),
      });
      setManualResult(res);
      setToken(res.token);
    } catch (err) {
      setModalError(err instanceof Error ? err.message : String(err));
    }
  };

  const isDeploying = Boolean(deployState?.running);

  return (
    <div className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-sm flex items-center justify-center p-3">
      <div className="w-full max-w-[444px] max-h-[93vh] rounded-2xl border border-slate-700/80 bg-slate-900 shadow-2xl flex flex-col overflow-hidden">
        {/* Modal Header */}
        <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
          <span className="font-semibold text-sm text-slate-100">
            VPS 中继自动部署与配置
          </span>
          <button
            type="button"
            disabled={isDeploying}
            onClick={onClose}
            className="text-slate-400 hover:text-white text-base leading-none px-1.5 py-0.5 rounded-lg hover:bg-slate-800 transition disabled:opacity-40"
            aria-label="关闭弹窗"
          >
            ×
          </button>
        </div>

        {/* Modal Tabs */}
        <div className="px-4 pt-3">
          <div className="grid grid-cols-2 p-1 rounded-xl bg-slate-950 border border-slate-800">
            <button
              type="button"
              disabled={isDeploying}
              onClick={() => {
                setTab('install');
                setModalError('');
              }}
              className={`h-8 rounded-lg text-xs font-medium transition ${
                tab === 'install'
                  ? 'bg-sky-600 text-white shadow-sm'
                  : 'text-slate-400 hover:text-slate-200'
              } disabled:opacity-60`}
            >
              一键自动部署 VPS
            </button>
            <button
              type="button"
              disabled={isDeploying}
              onClick={() => {
                setTab('connect');
                setModalError('');
              }}
              className={`h-8 rounded-lg text-xs font-medium transition ${
                tab === 'connect'
                  ? 'bg-sky-600 text-white shadow-sm'
                  : 'text-slate-400 hover:text-slate-200'
              } disabled:opacity-60`}
            >
              已有 VPS · 填入连接
            </button>
          </div>
        </div>

        {/* Modal Body */}
        <div className="p-4 overflow-y-auto space-y-3 text-xs">
          {modalError && (
            <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-rose-200 break-all">
              {modalError}
            </div>
          )}

          {tab === 'install' ? (
            showProgressView && deployState ? (
              /* ── Live Accordion Stepper View ──────────────────────── */
              <div className="space-y-2.5">
                <div className="flex items-center justify-between text-xs px-0.5">
                  <span className="text-slate-300 font-medium">
                    目标：{deployState.serverAddr} → *.{deployState.baseDomain}
                  </span>
                  {deployState.running && (
                    <span className="text-sky-400 animate-pulse font-medium">
                      自动部署中...
                    </span>
                  )}
                </div>

                {/* Collapsible Steps List */}
                <div className="space-y-1.5">
                  {(deployState.steps ?? []).map((step) => {
                    const stepLogs = step.logs ?? [];
                    const isExpanded = expandedStepId === step.id;
                    const elapsed = formatStepElapsed(step);
                    const borderClass =
                      step.status === 'running'
                        ? 'border-sky-500/50 bg-sky-500/5'
                        : step.status === 'error'
                        ? 'border-rose-500/50 bg-rose-500/5'
                        : step.status === 'warning'
                        ? 'border-amber-500/40 bg-amber-500/5'
                        : step.status === 'done'
                        ? 'border-emerald-500/25 bg-slate-950/60'
                        : 'border-slate-800/80 bg-slate-950/40';

                    return (
                      <div
                        key={step.id}
                        className={`rounded-xl border overflow-hidden transition-colors ${borderClass}`}
                      >
                        <button
                          type="button"
                          onClick={() =>
                            setExpandedStepId((cur) => (cur === step.id ? null : step.id))
                          }
                          className="w-full px-3 py-2 flex items-center justify-between gap-2 text-left hover:bg-white/[0.02] transition"
                        >
                          <div className="flex items-center gap-2 min-w-0">
                            <StepStatusIcon status={step.status} />
                            <div className="min-w-0">
                              <div
                                className={`font-medium truncate ${
                                  step.status === 'pending'
                                    ? 'text-slate-500'
                                    : step.status === 'error'
                                    ? 'text-rose-200'
                                    : 'text-slate-100'
                                }`}
                              >
                                {step.title}
                              </div>
                              {!isExpanded && step.summary && (
                                <div
                                  className={`text-[11px] truncate mt-0.5 ${
                                    step.status === 'error'
                                      ? 'text-rose-300'
                                      : step.status === 'warning'
                                      ? 'text-amber-300'
                                      : 'text-slate-400'
                                  }`}
                                >
                                  {step.summary}
                                </div>
                              )}
                            </div>
                          </div>

                          <div className="flex items-center gap-1.5 shrink-0 text-[11px] text-slate-500">
                            {elapsed && <span className="font-mono">{elapsed}</span>}
                            <span>{isExpanded ? '▲' : '▼'}</span>
                          </div>
                        </button>

                        {isExpanded && (
                          <div className="border-t border-slate-800/80 bg-slate-950/90 px-2.5 py-2 space-y-1.5">
                            {step.summary && (
                              <div
                                className={`text-[11px] font-medium ${
                                  step.status === 'error'
                                    ? 'text-rose-300'
                                    : step.status === 'warning'
                                    ? 'text-amber-300'
                                    : step.status === 'done'
                                    ? 'text-emerald-300'
                                    : 'text-sky-300'
                                }`}
                              >
                                {step.summary}
                              </div>
                            )}
                            <div className="max-h-36 overflow-y-auto font-mono text-[11px] leading-relaxed space-y-0.5">
                              {stepLogs.length === 0 ? (
                                <div className="text-slate-600 py-1">等待输出...</div>
                              ) : (
                                stepLogs.map((line, idx) => (
                                  <div
                                    key={idx}
                                    className={`break-all ${
                                      line.includes('[✗]') || line.includes('[错误]')
                                        ? 'text-rose-400'
                                        : line.includes('⚠') || line.includes('[!]')
                                        ? 'text-amber-300'
                                        : line.includes('✓') || line.includes('[✓]')
                                        ? 'text-emerald-300'
                                        : 'text-slate-300'
                                    }`}
                                  >
                                    {line}
                                  </div>
                                ))
                              )}
                              {step.id === expandedStepId && <div ref={activeLogEndRef} />}
                            </div>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>

                {/* Completion Banner */}
                {deployState.completed && deployState.success && (
                  <div className="rounded-xl border border-emerald-500/40 bg-emerald-500/10 p-3 space-y-2">
                    <div className="text-emerald-300 font-semibold">
                      VPS 部署并测试完成！配置已自动填入客户端
                    </div>
                    {!deployState.dnsReady && deployState.dnsMessage && (
                      <div className="rounded-lg border border-amber-500/35 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-200 leading-relaxed">
                        {deployState.dnsMessage}
                      </div>
                    )}
                    <div className="flex items-center gap-2 pt-0.5">
                      <button
                        type="button"
                        onClick={() => void handleCopyURI(deployState.connectionUri)}
                        className="h-9 px-3 rounded-xl bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 font-medium transition shrink-0"
                      >
                        {copiedURI ? '✓ 已复制连接串' : '复制连接串'}
                      </button>
                      <button
                        type="button"
                        onClick={onClose}
                        className="flex-1 h-9 rounded-xl bg-emerald-500 hover:bg-emerald-400 text-slate-950 font-semibold transition"
                      >
                        完成并去启动隧道
                      </button>
                    </div>
                  </div>
                )}

                {/* Running / Failed Bottom Actions */}
                {deployState.running && (
                  <button
                    type="button"
                    onClick={() => void handleCancelDeploy()}
                    className="w-full h-9 rounded-xl bg-rose-600/80 hover:bg-rose-500 text-white font-semibold transition"
                  >
                    取消部署
                  </button>
                )}

                {deployState.completed && !deployState.success && (
                  <div className="grid grid-cols-2 gap-2 pt-1">
                    <button
                      type="button"
                      onClick={() => setShowProgressView(false)}
                      className="h-9 rounded-xl bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 font-medium transition"
                    >
                      返回修改参数
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleStartAutoDeploy()}
                      className="h-9 rounded-xl bg-sky-500 hover:bg-sky-400 text-slate-950 font-semibold transition"
                    >
                      重试部署
                    </button>
                  </div>
                )}
              </div>
            ) : (
              /* ── Foolproof Auto-Deploy Form ───────────────────────── */
              <div className="space-y-2.5">
                <p className="text-[11px] text-slate-400 leading-relaxed">
                  只需填写 VPS 连接信息与域名，软件将自动通过 SSH 上传脚本、安装配置{' '}
                  <span className="text-slate-200">frps + Caddy 自动 HTTPS</span>{' '}
                  并完成连通测试（SSH 密码/私钥仅在内存使用，不落盘保存）。
                </p>

                <div className="space-y-1">
                  <label className="block text-slate-300 font-medium">
                    隧道基础域名 <span className="text-rose-400">*</span>
                  </label>
                  <input
                    type="text"
                    disabled={isActive}
                    value={baseDomain}
                    onChange={(e) => setBaseDomain(e.target.value)}
                    placeholder="例如 t.example.com（泛域名 *.t.example.com）"
                    className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500"
                  />
                </div>

                <div className="grid grid-cols-[1fr_76px] gap-2">
                  <div className="space-y-1">
                    <label className="block text-slate-300 font-medium">
                      VPS IP / 地址 <span className="text-rose-400">*</span>
                    </label>
                    <input
                      type="text"
                      value={sshHost}
                      onChange={(e) => setSshHost(e.target.value)}
                      placeholder="例如 123.45.67.89"
                      className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="block text-slate-300 font-medium">SSH 端口</label>
                    <input
                      type="number"
                      min={1}
                      max={65535}
                      value={sshPort}
                      onChange={(e) => setSshPort(e.target.value)}
                      className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-2 font-mono text-xs text-center text-slate-100 focus:outline-none focus:border-sky-500"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-[110px_1fr] gap-2 items-end">
                  <div className="space-y-1">
                    <label className="block text-slate-300 font-medium">SSH 用户名</label>
                    <input
                      type="text"
                      value={sshUser}
                      onChange={(e) => setSshUser(e.target.value)}
                      placeholder="root"
                      className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 focus:outline-none focus:border-sky-500"
                    />
                  </div>
                  <div className="grid grid-cols-2 p-1 rounded-xl bg-slate-950 border border-slate-800 h-9">
                    <button
                      type="button"
                      onClick={() => setAuthType('password')}
                      className={`rounded-lg text-xs font-medium transition ${
                        authType === 'password'
                          ? 'bg-slate-800 text-sky-300'
                          : 'text-slate-400 hover:text-slate-200'
                      }`}
                    >
                      密码登录
                    </button>
                    <button
                      type="button"
                      onClick={() => setAuthType('key')}
                      className={`rounded-lg text-xs font-medium transition ${
                        authType === 'key'
                          ? 'bg-slate-800 text-sky-300'
                          : 'text-slate-400 hover:text-slate-200'
                      }`}
                    >
                      密钥登录
                    </button>
                  </div>
                </div>

                {authType === 'password' ? (
                  <div className="space-y-1">
                    <label className="block text-slate-300 font-medium">
                      SSH 登录密码 <span className="text-rose-400">*</span>
                    </label>
                    <div className="relative">
                      <input
                        type={showPassword ? 'text' : 'password'}
                        value={sshPassword}
                        onChange={(e) => setSshPassword(e.target.value)}
                        placeholder="输入 VPS root / sudo 用户密码"
                        className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 pl-3 pr-12 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500"
                      />
                      <button
                        type="button"
                        onClick={() => setShowPassword((v) => !v)}
                        className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-200"
                      >
                        {showPassword ? '隐藏' : '显示'}
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="space-y-2">
                    <div className="flex items-center justify-between">
                      <label className="text-slate-300 font-medium">
                        SSH 私钥 <span className="text-rose-400">*</span>
                      </label>
                      <button
                        type="button"
                        onClick={() => void handlePickKeyFile()}
                        className="text-sky-400 hover:text-sky-300 transition"
                      >
                        选择本地私钥文件...
                      </button>
                    </div>
                    {keyPath && (
                      <div className="rounded-lg bg-slate-950 border border-sky-500/35 px-2.5 py-1.5 flex items-center justify-between gap-2 font-mono text-[11px] text-sky-300">
                        <span className="truncate">{keyPath}</span>
                        <button
                          type="button"
                          onClick={() => setKeyPath('')}
                          className="text-slate-400 hover:text-white shrink-0"
                        >
                          清除
                        </button>
                      </div>
                    )}
                    {!keyPath && (
                      <textarea
                        rows={3}
                        value={privateKey}
                        onChange={(e) => setPrivateKey(e.target.value)}
                        placeholder="粘贴 -----BEGIN OPENSSH PRIVATE KEY----- ... 或点击右上角选择文件"
                        className="w-full rounded-xl bg-slate-950 border border-slate-700/80 p-2.5 font-mono text-[11px] text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500 resize-none"
                      />
                    )}
                    <input
                      type="password"
                      value={passphrase}
                      onChange={(e) => setPassphrase(e.target.value)}
                      placeholder="私钥加密口令（若私钥未设密码请留空）"
                      className="w-full h-8 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500"
                    />
                  </div>
                )}

                {/* Collapsible Optional Deploy Settings */}
                <div className="rounded-xl border border-slate-800 bg-slate-950/50 overflow-hidden">
                  <button
                    type="button"
                    onClick={() => setAdvancedDeployOpen((v) => !v)}
                    className="w-full px-3 py-2 flex items-center justify-between text-[11px] text-slate-400 hover:text-slate-200 transition"
                  >
                    <span>高级部署参数（端口 / 自定义 Token / 邮箱，默认无需修改）</span>
                    <span>{advancedDeployOpen ? '▲' : '▼'}</span>
                  </button>
                  {advancedDeployOpen && (
                    <div className="px-3 pb-3 pt-1.5 border-t border-slate-800/80 space-y-2">
                      <div className="grid grid-cols-[90px_1fr] gap-2">
                        <div className="space-y-1">
                          <label className="text-[11px] text-slate-400">frps 端口</label>
                          <input
                            type="number"
                            value={serverPort}
                            onChange={(e) => setServerPort(e.target.value)}
                            className="w-full h-8 rounded-lg bg-slate-950 border border-slate-700 px-2 font-mono text-xs text-center text-slate-100"
                          />
                        </div>
                        <div className="space-y-1">
                          <div className="flex items-center justify-between">
                            <label className="text-[11px] text-slate-400">自定义 Token（留空自动生成）</label>
                            <button
                              type="button"
                              onClick={() => void handleRandomToken()}
                              className="text-[11px] text-sky-400 hover:text-sky-300"
                            >
                              随机
                            </button>
                          </div>
                          <input
                            type="text"
                            value={token}
                            onChange={(e) => setToken(e.target.value)}
                            placeholder="自动生成 32 位强密钥"
                            className="w-full h-8 rounded-lg bg-slate-950 border border-slate-700 px-2.5 font-mono text-xs text-slate-100 placeholder:text-slate-600"
                          />
                        </div>
                      </div>
                      <input
                        type="email"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                        placeholder="HTTPS 证书邮箱（可选）"
                        className="w-full h-8 rounded-lg bg-slate-950 border border-slate-700 px-2.5 font-mono text-xs text-slate-100 placeholder:text-slate-600"
                      />
                    </div>
                  )}
                </div>

                {/* Primary One-Click Deploy CTA */}
                <button
                  type="button"
                  disabled={isActive}
                  onClick={() => void handleStartAutoDeploy()}
                  className="w-full h-10 rounded-xl bg-gradient-to-r from-sky-500 to-emerald-500 hover:from-sky-400 hover:to-emerald-400 text-slate-950 font-semibold text-xs shadow-md transition disabled:opacity-50"
                >
                  一键自动上传、部署并测试 VPS
                </button>

                {/* Subtle fallback for manual SSH users */}
                <div className="flex items-center justify-between text-[11px] text-slate-500 pt-0.5">
                  <span>前置：泛域名 *.{baseDomain || 'domain'} 解析到 VPS，放行 TCP 80/443/{serverPort || '7000'}</span>
                  <button
                    type="button"
                    onClick={() => void handleGenerateManualCmd()}
                    className="text-slate-400 hover:text-sky-300 shrink-0 ml-2 underline"
                  >
                    手动命令
                  </button>
                </div>

                {manualResult && (
                  <div className="rounded-xl border border-slate-700 bg-slate-950 p-2.5 space-y-1.5">
                    <div className="flex items-center justify-between">
                      <span className="text-[11px] text-slate-300">手动 SSH 一行安装命令：</span>
                      <button
                        type="button"
                        onClick={async () => {
                          await backend.copyText(manualResult.oneLineCmd);
                          setCopiedCmd(true);
                          setTimeout(() => setCopiedCmd(false), 1600);
                        }}
                        className="px-2 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-sky-300 text-[11px]"
                      >
                        {copiedCmd ? '✓ 已复制' : '复制'}
                      </button>
                    </div>
                    <div className="font-mono text-[10px] text-slate-400 break-all max-h-16 overflow-y-auto select-all">
                      {manualResult.oneLineCmd}
                    </div>
                  </div>
                )}
              </div>
            )
          ) : (
            /* ── Existing VPS Connect Tab ────────────────────────────── */
            <div className="space-y-3">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <label className="text-slate-300 font-medium">快速导入（可选）</label>
                  {parseFeedback && (
                    <span className="text-emerald-400">{parseFeedback}</span>
                  )}
                </div>
                <input
                  type="text"
                  disabled={isActive}
                  value={pasteInput}
                  onChange={(e) => void handlePasteImport(e.target.value)}
                  placeholder="粘贴 sb-tunnel://<token>@t.example.com?... 或脚本输出"
                  className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500 disabled:opacity-60"
                />
              </div>

              <div className="space-y-1.5">
                <label className="block text-slate-300 font-medium">
                  基础域名 <span className="text-rose-400">*</span>
                </label>
                <input
                  type="text"
                  disabled={isActive}
                  value={baseDomain}
                  onChange={(e) => setBaseDomain(e.target.value)}
                  placeholder="例如 t.example.com"
                  className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500 disabled:opacity-60"
                />
              </div>

              <div className="grid grid-cols-[1fr_92px] gap-2">
                <div className="space-y-1.5">
                  <label className="block text-slate-300 font-medium">
                    VPS 地址（留空同基础域名）
                  </label>
                  <input
                    type="text"
                    disabled={isActive}
                    value={serverAddr}
                    onChange={(e) => setServerAddr(e.target.value)}
                    placeholder="域名或公网 IP"
                    className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-3 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500 disabled:opacity-60"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="block text-slate-300 font-medium">控制端口</label>
                  <input
                    type="number"
                    disabled={isActive}
                    min={1}
                    max={65535}
                    value={serverPort}
                    onChange={(e) => setServerPort(e.target.value)}
                    className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 px-2.5 font-mono text-xs text-center text-slate-100 focus:outline-none focus:border-sky-500 disabled:opacity-60"
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <label className="text-slate-300 font-medium">
                    认证 Token <span className="text-rose-400">*</span>
                  </label>
                  <button
                    type="button"
                    disabled={isActive}
                    onClick={() => void handleRandomToken()}
                    className="text-sky-400 hover:text-sky-300 transition disabled:opacity-50"
                  >
                    随机生成
                  </button>
                </div>
                <div className="relative">
                  <input
                    type={showToken ? 'text' : 'password'}
                    disabled={isActive}
                    value={token}
                    onChange={(e) => setToken(e.target.value)}
                    placeholder="填入 frps auth.token"
                    className="w-full h-9 rounded-xl bg-slate-950 border border-slate-700/80 pl-3 pr-12 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:outline-none focus:border-sky-500 disabled:opacity-60"
                  />
                  <button
                    type="button"
                    onClick={() => setShowToken((v) => !v)}
                    className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-200"
                  >
                    {showToken ? '隐藏' : '显示'}
                  </button>
                </div>
              </div>

              {healthResult && (
                <div
                  className={`rounded-xl border px-3 py-2 text-[11px] leading-relaxed space-y-1 ${
                    healthResult.ok && healthResult.dnsReady
                      ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200'
                      : healthResult.ok
                      ? 'border-amber-500/40 bg-amber-500/10 text-amber-200'
                      : 'border-rose-500/40 bg-rose-500/10 text-rose-200'
                  }`}
                >
                  <div className="font-semibold">{healthResult.summary}</div>
                  {healthResult.dnsMessage && (
                    <div className="opacity-85">{healthResult.dnsMessage}</div>
                  )}
                </div>
              )}

              <div className="pt-1 flex items-center gap-2">
                <button
                  type="button"
                  disabled={testingHealth}
                  onClick={() => void handleTestVPSHealth()}
                  className="h-9 px-3 rounded-xl bg-emerald-500/15 hover:bg-emerald-500/25 text-emerald-300 border border-emerald-500/35 font-medium transition shrink-0 disabled:opacity-50"
                >
                  {testingHealth ? '检测中...' : '测试 VPS 状态'}
                </button>
                <button
                  type="button"
                  onClick={() => void handleCopyURI()}
                  className="h-9 px-2.5 rounded-xl bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 font-medium transition shrink-0"
                >
                  {copiedURI ? '✓ 已复制' : '复制连接串'}
                </button>
                <button
                  type="button"
                  disabled={isActive}
                  onClick={() => void handleSaveConnect()}
                  className="flex-1 h-9 rounded-xl bg-sky-500 hover:bg-sky-400 text-slate-950 font-semibold transition disabled:opacity-50"
                >
                  保存并使用
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
