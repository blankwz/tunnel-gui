# Tunnel GUI 融合接入指南（CLI / Sidecar / 页面嵌套）

`tunnel-gui` 采用**单二进制多模式架构**：你只需要在自己的项目中**指定 `tunnel-gui` 可执行文件的路径**（macOS 为 `Tunnel GUI.app/Contents/MacOS/tunnel-gui`，Windows 为 `tunnel-gui.exe`），即可：

1. **可视化融合（推荐）**：以 Sidecar 边车模式拉起本地服务，在你的软件设置页里直接通过 `<iframe>` 嵌套完整的 Tunnel GUI 界面，用户可点点点配置 Cloudflare / 自建 FRP 并实时联动公网地址；
2. **纯 API / SDK 融合**：通过 `--no-ui` 仅开启本地 REST API + SSE 事件流，复用全套内网穿透与断线自愈引擎；
3. **极简 CLI 脚本模式**：一行命令 `tunnel-gui start --local :8787 --json` 直接获取公网地址。

---

## 一、核心原理与架构逻辑

### 1.1 运行模式自动切换

| 启动方式 | 模式 | 适用场景 |
| --- | --- | --- |
| `tunnel-gui`（无参数 / 双击） | Wails 桌面 GUI | 独立桌面端使用（含系统托盘与单实例锁） |
| `tunnel-gui serve [flags]` | **Sidecar 边车模式** | 供其他项目融合：提供 `127.0.0.1` REST API + SSE + 内嵌 React 设置页（`?embed=1`） |
| `tunnel-gui start [flags]` | **前台 CLI 模式** | 脚本 / CI / 终端快速穿透，支持 `--json` NDJSON 事件流 |

### 1.2 五大工程级保障机制

1. **动态端口（`--port 0`）+ `stdout` 单行 JSON 握手**
   由操作系统分配空闲端口，绝不与宿主或第三方软件冲突。启动就绪后立即向 `stdout` 输出一行标准 JSON：
   ```json
   {"ready":true,"pid":48210,"host":"127.0.0.1","port":54321,"url":"http://127.0.0.1:54321","apiBase":"http://127.0.0.1:54321/api/v1","embedUrl":"http://127.0.0.1:54321/?embed=1&token=9f8a...","token":"9f8a...","dataDir":"/path/to/data"}
   ```
2. **安全隔离（仅本机 + 一次性随机 Token + CSP）**
   - 默认仅监听 `127.0.0.1`，禁止局域网外部机器控制隧道；
   - 每次启动生成 32 位随机 Token（或由宿主 `--token` 指定），API 必须携带 `Authorization: Bearer <token>`；
   - `embedUrl` 首次在 `<iframe>` 加载后，前端会自动读取 `token` 存入内存并立即从地址栏抹除（同时服务端种下 `HttpOnly` Cookie），并通过 `Content-Security-Policy: frame-ancestors` 精确放行授权宿主源。
3. **配置隔离（`--data-dir`）**
   宿主指定独立目录后，`config.json`、`config.json.bak`、`tunnel-gui.log` 全部存放在该目录内，与用户电脑上独立安装的桌面版 `tunnel-gui` **完全隔离、互不覆盖**，且不触发桌面版单实例锁。
4. **前端无缝双栈 & `postMessage` 双向联动**
   `wailsBridge.ts` 自动识别非 Wails 环境并切换为 `REST + SSE`；当 URL 带 `?embed=1` 时自动隐藏托盘/开机自启等桌面专属项，并在隧道状态或公网 URL 变更时主动向宿主发送 `window.parent.postMessage`。
5. **宿主同生共死（Parent Watchdog）**
   传入 `--parent-pid <宿主PID>` 或 `--watch-stdin`（保持 stdin 管道打开），当宿主正常关闭或意外崩溃时，Sidecar 在 1 秒内感知并优雅停止所有 `cloudflared` / `frpc` 子进程后退出，**零僵尸进程残留**。

---

## 二、交互流程图

### 2.1 全生命周期时序图（宿主 ↔ Sidecar ↔ iframe ↔ 隧道引擎）

```mermaid
sequenceDiagram
    autonumber
    participant Host as 宿主应用 (Electron/Web/Python/Go)
    participant Sidecar as tunnel-gui serve (127.0.0.1)
    participant Iframe as 内嵌设置页 (iframe ?embed=1)
    participant Engine as 隧道引擎 (CF / FRP)

    Host->>Sidecar: spawn("tunnel-gui", ["serve", "--port", "0", "--data-dir", "...", "--parent-pid", PID])
    Sidecar-->>Host: stdout 输出单行 JSON { ready, port, apiBase, embedUrl, token }
    Host->>Iframe: 渲染 <iframe src={embedUrl} />
    Iframe->>Sidecar: GET /?embed=1&token=... (校验 Token + 返回 CSP/Cookie)
    Iframe->>Sidecar: GET /api/v1/events?token=... (建立 SSE 实时事件流)
    Iframe->>Sidecar: PUT /api/v1/config & POST /api/v1/tunnels/start
    Sidecar->>Engine: 启动 cloudflared / 内嵌 frpc (自动 TUN 绕过与断线自愈)
    Engine-->>Sidecar: 隧道上线，返回公网 URL
    Sidecar-->>Iframe: SSE 推送 tunnel:status / tunnel:url
    Iframe-->>Host: window.parent.postMessage({ source: "tunnel-gui", event: "tunnel:url", data })
    Note over Host,Sidecar: 宿主退出或崩溃时，Watchdog 检测到父进程消失/stdin EOF
    Sidecar->>Engine: SIGTERM 优雅关闭全部隧道进程并自退
```

### 2.2 融合接入选型图

```mermaid
flowchart LR
    A["其他项目需要内网穿透能力"] --> B{"是否需要复用可视化设置页?"}
    B -- "是 (推荐)" --> C["拉起 tunnel-gui serve --port 0"]
    C --> D["读取 stdout JSON 中的 embedUrl"]
    D --> E["前端嵌入 iframe + 监听 postMessage"]
    B -- "否，只要后台能力" --> F{"长驻多隧道还是单次脚本?"}
    F -- "长驻多隧道" --> G["tunnel-gui serve --port 0 --no-ui + 调 REST/SSE"]
    F -- "单次脚本" --> H["tunnel-gui start --local :8787 --json"]
```

---

## 三、CLI 参数与接口速查

### 3.1 `tunnel-gui serve` 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--host` | `127.0.0.1` | 监听地址（安全起见建议保持 `127.0.0.1`） |
| `--port` | `0` | 监听端口，`0` 表示由系统自动分配空闲端口 |
| `--token` | 随机 32 位 hex | API 与嵌入页鉴权 Token |
| `--no-auth` | `false` | 关闭鉴权（仅建议本地临时调试） |
| `--data-dir` | 系统配置目录 | **强烈建议指定**，隔离宿主的 `config.json` 与日志 |
| `--allow-origin` | 本机默认白名单 | 逗号分隔的允许嵌入/CORS 源，例如 `http://localhost:3000` 或 `*` |
| `--no-ui` | `false` | 关闭内嵌 React 前端，仅提供 REST API + SSE |
| `--auto-start` | `false` | 边车就绪后自动拉起已保存配置中启用的隧道 |
| `--parent-pid` | `0` | 宿主 PID；父进程退出时边车自动停隧道并自退 |
| `--watch-stdin` | `false` | 监听 stdin EOF；宿主断开管道时自动停隧道并自退 |

### 3.2 核心 REST API & SSE 端点

所有 `/api/v1/*`（除 `/api/v1/health`）均需带请求头 `Authorization: Bearer <token>`（SSE 可用 `?token=<token>`）：

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/health` | 健康检查（免鉴权），返回 `{ ok, pid, state, publicUrl, dataDir }` |
| `GET /api/v1/events` | SSE 实时事件流：`tunnel:status`、`tunnel:url`、`tunnel:log`、`config:updated`、`downloader:progress` |
| `GET /api/v1/config` / `PUT /api/v1/config` | 读取 / 保存完整配置 |
| `GET /api/v1/status` | 获取当前所有隧道与节点运行状态快照 |
| `POST /api/v1/tunnels/start` / `stop` | 启动 / 停止全部启用隧道（`start` 请求体可传新配置，留空则用已保存配置） |
| `POST /api/v1/tunnels/{id}/start` / `stop` | 独立启停单条隧道 |
| `POST /api/v1/nodes/{id}/start` / `stop` | 独立热启停单个本机端口线路 |
| `GET /api/v1/cf/binary` / `POST /api/v1/cf/download` | 检测 / 一键下载 `cloudflared` |
| `POST /api/v1/probe/local` / `probe/public` | 检测本机端口监听 / 公网地址连通性 |
| `POST /api/v1/shutdown` | 优雅关闭所有隧道并退出边车进程 |

### 3.3 `iframe` ↔ 宿主 `postMessage` 协议

- **iframe 主动推送给宿主**：
  ```ts
  // 宿主监听 window.addEventListener('message', (e) => ...)
  // e.data 格式：
  { source: 'tunnel-gui', event: 'tunnel:url', data: 'https://xxx.trycloudflare.com' }
  { source: 'tunnel-gui', event: 'tunnel:status', data: TunnelStatus }
  { source: 'tunnel-gui', event: 'config:updated', data: AppConfig }
  ```
- **宿主反向控制 iframe**：
  ```ts
  iframe.contentWindow.postMessage({ target: 'tunnel-gui', action: 'getStatus' }, '*');
  iframe.contentWindow.postMessage({ target: 'tunnel-gui', action: 'start' }, '*');
  iframe.contentWindow.postMessage({ target: 'tunnel-gui', action: 'stop' }, '*');
  ```

---

## 四、完整接入代码示例

### 示例 A：Node.js / Electron 宿主拉起 Sidecar（25 行）

```ts
import { spawn, ChildProcess } from 'node:child_process';
import readline from 'node:readline';

export interface TunnelHandshake {
  ready: boolean;
  pid: number;
  port: number;
  url: string;
  apiBase: string;
  embedUrl: string;
  token: string;
  dataDir: string;
}

export function startTunnelSidecar(binPath: string, dataDir: string, allowOrigin = 'http://localhost:3000') {
  return new Promise<{ proc: ChildProcess; info: TunnelHandshake; stop: () => Promise<void> }>((resolve, reject) => {
    const proc = spawn(
      binPath,
      [
        'serve',
        '--port', '0',
        '--data-dir', dataDir,
        '--allow-origin', allowOrigin,
        '--parent-pid', String(process.pid),
      ],
      { stdio: ['pipe', 'pipe', 'pipe'] },
    );

    const rl = readline.createInterface({ input: proc.stdout! });
    rl.once('line', (line) => {
      try {
        const info = JSON.parse(line) as TunnelHandshake;
        if (!info.ready) return reject(new Error('Sidecar not ready: ' + line));
        const stop = async () => {
          await fetch(`${info.apiBase}/shutdown`, {
            method: 'POST',
            headers: { Authorization: `Bearer ${info.token}` },
          }).catch(() => {});
          proc.kill();
        };
        resolve({ proc, info, stop });
      } catch (err) {
        reject(err);
      }
    });

    proc.once('error', reject);
  });
}
```

### 示例 B：宿主前端 React 嵌入设置页面并实时拿公网地址

```tsx
import React, { useEffect, useState } from 'react';

export function TunnelSettingsPanel({ embedUrl }: { embedUrl: string }) {
  const [publicUrl, setPublicUrl] = useState('');
  const [state, setState] = useState<'stopped' | 'starting' | 'running' | 'error'>('stopped');

  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      const msg = ev.data;
      if (!msg || msg.source !== 'tunnel-gui') return;
      if (msg.event === 'tunnel:url' && typeof msg.data === 'string') {
        setPublicUrl(msg.data);
      }
      if (msg.event === 'tunnel:status' && msg.data) {
        setState(msg.data.state);
        if (msg.data.publicUrl) setPublicUrl(msg.data.publicUrl);
      }
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, []);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <div style={{ padding: '8px 12px', fontSize: 13 }}>
        当前状态：<b>{state}</b> {publicUrl && <> · 公网地址：<a href={publicUrl} target="_blank">{publicUrl}</a></>}
      </div>
      <iframe
        src={embedUrl}
        title="Tunnel GUI 设置"
        style={{ width: '100%', flex: 1, minHeight: 540, border: 'none', borderRadius: 12 }}
        allow="clipboard-write"
      />
    </div>
  );
}
```

### 示例 C：Python 宿主拉起并调用 REST API

```python
import json, os, subprocess, urllib.request

proc = subprocess.Popen(
    [
        "/path/to/tunnel-gui",
        "serve",
        "--port", "0",
        "--data-dir", "./my-app-tunnel-data",
        "--parent-pid", str(os.getpid()),
    ],
    stdout=subprocess.PIPE,
    text=True,
)
info = json.loads(proc.stdout.readline())
print("Embed UI:", info["embedUrl"])

req = urllib.request.Request(
    f"{info['apiBase']}/status",
    headers={"Authorization": f"Bearer {info['token']}"},
)
with urllib.request.urlopen(req) as resp:
    print("Status:", resp.read().decode())
```

### 示例 D：纯 CLI 一行命令穿透（脚本 / CI）

```bash
# 直接暴露本机 8787 端口，以 NDJSON 输出事件（包含公网 URL）
/path/to/tunnel-gui start --local 127.0.0.1:8787 --provider cf-quick --json
```

---

## 五、一键复制给 AI，帮你自动接入（AI 提示词模板）

> 直接复制下方整段提示词，替换最顶部 **3 个配置项**，发给 Cursor / Claude Code / Antigravity / Windsurf 等任意 AI 编程助手，即可自动完成全套融合接入：

````markdown
请帮我把 `tunnel-gui`（一个支持 Sidecar 边车模式和可嵌入设置页面的内网穿透工具）融合接入到当前项目中。

### 1. 我的项目参数（请按此配置）
- `tunnel-gui` 可执行文件路径：`<请填写路径，例如 /Applications/Tunnel GUI.app/Contents/MacOS/tunnel-gui 或 ./bin/tunnel-gui.exe>`
- 需要穿透的本机服务地址与端口：`<例如 127.0.0.1:8787>`
- 独立配置数据目录：`<例如当前项目数据目录下的 ./tunnel-data>`
- 宿主前端地址（用于允许 iframe 嵌套）：`<例如 http://localhost:3000，Electron 填 * 或 file://>`

### 2. `tunnel-gui` 的 Sidecar 协议规范
1. **启动命令**：
   以子进程启动：
   `<BIN_PATH> serve --port 0 --data-dir <DATA_DIR> --allow-origin <HOST_ORIGIN> --parent-pid <当前宿主进程PID>`
   - `--port 0` 表示系统自动分配空闲端口，避免端口冲突。
   - `--parent-pid` 会在宿主退出或崩溃时自动停止全部隧道并退出，防僵尸进程。
2. **就绪握手**：
   启动后 `stdout` 第一行会输出单行 JSON：
   `{"ready":true,"pid":123,"host":"127.0.0.1","port":54321,"url":"http://127.0.0.1:54321","apiBase":"http://127.0.0.1:54321/api/v1","embedUrl":"http://127.0.0.1:54321/?embed=1&token=xxx","token":"xxx","dataDir":"..."}`
3. **鉴权与 API**：
   - 所有 `/api/v1/*` 请求（除 `GET /api/v1/health`）需带请求头 `Authorization: Bearer <token>`。
   - 常用接口：
     - `GET /api/v1/config` / `PUT /api/v1/config`（读取与保存配置，可在首次启动时把默认 `nodes[0].port` 设为我的本机端口）
     - `GET /api/v1/status`（获取 `{ state, publicUrl, tunnels, nodes }`）
     - `POST /api/v1/tunnels/start` / `POST /api/v1/tunnels/stop`
     - `GET /api/v1/events?token=<token>`（SSE 实时事件流：`tunnel:status` / `tunnel:url` / `tunnel:log`）
     - `POST /api/v1/shutdown`（优雅退出边车）
4. **前端页面嵌套与联动**：
   - 在我的项目设置页中嵌入 `<iframe src={embedUrl} allow="clipboard-write" />` 即可展示完整可视化设置界面（已自动隐藏桌面托盘/开机自启项）。
   - iframe 会通过 `window.parent.postMessage` 向宿主推送事件：
     `{ source: 'tunnel-gui', event: 'tunnel:url' | 'tunnel:status' | 'config:updated', data }`。

### 3. 请帮我完成以下改造
1. **后端/主进程封装 Sidecar 管理器**：
   - 支持配置 `tunnel-gui` 路径，启动并解析 `stdout` 第一行 JSON 握手信息；
   - 首次初始化时如 `nodes[0].port` 不是我的本机端口，自动通过 `PUT /api/v1/config` 预填好我的本机端口；
   - 暴露获取 `embedUrl` 与当前公网 URL 的内部接口给前端；
   - 在应用退出钩子中调用 `POST /api/v1/shutdown` 并清理子进程。
2. **前端新增「内网穿透 / 公网访问」设置入口**：
   - 渲染 `<iframe src={embedUrl} />` 展示完整的 Tunnel GUI 设置与状态界面；
   - 监听 `window` 的 `message` 事件（过滤 `source === 'tunnel-gui'`），把实时公网地址同步展示在宿主界面中。
3. **自测验证**：
   - 确保 Sidecar 拉起、iframe 加载、配置保存与宿主退出清理均正常工作。
````
