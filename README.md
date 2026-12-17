# Tunnel GUI (`tunnel-gui`)

[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Wails](https://img.shields.io/badge/Wails-v2.9-DF0000)](https://wails.io/)
[![React](https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=black)](https://react.dev/)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](./LICENSE)

> [!IMPORTANT]
> 本项目是 [**`sb-tunnel-gui`**](https://github.com/blankwz/sb-tunnel-gui)（自建 VPS + 内嵌 `frpc` + Caddy 自动 HTTPS）与 [**`zt-tunnel-gui`**](https://github.com/blankwz/zt-tunnel-gui)（Cloudflare `cloudflared` Quick Tunnel & Zero Trust）的**融合升级版**。原两个单引擎仓库现已归档，后续所有新功能与维护均统一在本仓库进行。

统一、极简、可视化的内网穿透桌面工具，基于 **Go + Wails v2 + React 18 + TypeScript + Tailwind CSS** 构建，编译为单文件桌面程序（FRP 引擎直接内嵌编译，Cloudflare 引擎支持一键自动下载）。

---

## 核心升级与特性

- **双轨选型（智能引导 + 专家直选）**：
  - 首次打开通过两个是非题（**有没有域名？** × **有没有 VPS？**）自动推荐最省心的方案，也可随时跳过引导直接切换引擎：
    - **无域名 + 无 VPS** → `CF Quick`（免账号，自动生成 `https://*.trycloudflare.com`）
    - **有域名 + 无 VPS** → `CF Zero Trust`（填 Token 走 Cloudflare 固定域名）
    - **有域名 + 有 VPS** → `FRP · HTTPS`（内置纯 Go 一键 SSH 自动部署 VPS `frps + Caddy`，国内直连低延迟，支持随机/固定子域）
    - **无域名 + 有 VPS** → `FRP · TCP`（无需域名与证书，直接通过 `VPS_IP:远程端口` 暴露）
- **双视图一键切换（自动记忆偏好）**：
  - **节点连线拓扑图**：三段式 `本机节点 ━━ 隧道节点 ━━ 远程节点` 动态 SVG 贝塞尔连线画布，同线路同色编码（6 色循环），Hover 浮现操作按钮，极简纯净。
  - **极简通道列表**：高密度单行路由视图，端口为主、IP 为辅，一屏轻松管理 5–10 条线路，窄窗口同样清晰。
- **多端口管理 + 单线路热启停**：
  - 支持同时添加多个本机端口节点（默认 `127.0.0.1`，可改局域网 IP），自带本地端口监听绿灯检测。
  - 既有中央 **「全部启动 / 全部停止」总闸**，也支持每条线路独立 **`▶ / ■` 热启停**（`CF Quick` 独立托管多进程，`FRP` 基于 `UpdateAllConfigurer` 零断流热增删代理）。
- **生产级稳定性加固**：
  - Cloudflare 默认使用更稳的 **`HTTP/2 (TCP 443)`** 协议，避免国内/防火墙环境下 UDP/QUIC 丢包卡死；若手动启用 QUIC/Auto 且 45 秒内连续超时 ≥ 3 次，**自动无感降级为 HTTP/2 重连**，并支持异常退避自动恢复。
  - FRP 显式开启长连接心跳保活（15s / 45s），内置分段错误诊断与一键修复。
  - Windows 下零黑框（`CREATE_NO_WINDOW`）+ Job Object 进程守卫防残留 + 零 CGO 系统托盘与开机自启。
- **可插拔引擎架构**：Go 后端通过统一 `tunnel.Provider` 与 `tunnel.NodeController` 接口纳管引擎，方便后续扩展 SSH 反向隧道、Tailscale Funnel 等。
- **CLI / Local Sidecar 边车模式 + `<iframe>` 嵌入式融合**：同一二进制支持 `tunnel-gui serve --port 0`（REST API + SSE + 内嵌完整设置页，支持 `--data-dir` 配置隔离、`--parent-pid` 级联清理与 `postMessage` 双向联动）及 `tunnel-gui start --json` 前台 CLI 模式，方便其他项目指定路径即可快速融合。详见 [**融合接入指南 & 一键 AI 接入提示词（docs/INTEGRATION.md）**](./docs/INTEGRATION.md)。

---

## 开发与编译

```bash
# 1. 构建前端
cd frontend && npm install && npm run build && cd ..

# 2. 运行全部 Go 单元测试与端到端集成测试
go test -v ./...

# 3. 打包正式 macOS .app 应用包与 .dmg 安装镜象（带图标、无终端黑框）
./scripts/package-mac.sh 1.0.0

# 4. 交叉编译 Windows 单文件 .exe（无需 CGO、无黑框）
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o build/bin/tunnel-gui.exe .
```

---

## 开源协议

本项目基于 [MIT License](./LICENSE) 开源。
