# mesh-node-runtime

Tailscale 网格上的 **电脑节点服务器**（**Go**）：薄控制面 + 可插能力。低内存常驻。

默认端口族 **9700+**。节点目录用 **SQLite**（`data/registry.db`，WAL）。

## 资源目录

媒体等资源默认落在 **`E:\Resource`**（可用环境变量 `MESH_NODE_RESOURCE_DIR` 改）：

| 路径 | 用途 |
|------|------|
| `E:\Resource\music\` | 音频曲库（`/media/` · `/api/tracks`） |
| `E:\Resource\ssr-scripts\` | ScreenSoundRec 已发布剧本 |
| 项目内 `music\` | **Junction** → `E:\Resource\music` |

手动重建联接：

```powershell
.\scripts\link-resources.ps1
```

## 一键启动（推荐）

双击或在终端执行：

```bat
cd /d d:\code\mesh-node-runtime
start.bat
```

或：

```powershell
cd d:\code\mesh-node-runtime
.\start.ps1
.\start.ps1 -Background
```

脚本会自动：

1. 把 Go 加进 PATH（若已安装）  
2. 设置 `GOPROXY=https://goproxy.cn,direct`（未设置时）  
3. **检测 Tailscale**：未安装 / 未登录会提示（可打开本机安装包或官网）；`-SkipTailscaleCheck` 跳过  
4. 读取 **HostName**（本机名）+ Tailscale MagicDNS/IP，显示名形如 `home-server@DESKTOP-xxx`  
5. 结束旧的 `mesh-node`；若 9700 被占则尝试 9701–9704（只强杀自己的进程）  
6. 源码有变更才重新 `go build`  
7. 启动后把 host 信息同步到 GitHub Gist：**有差异才更新**（`scripts/sync-host-gist.ps1`）  

### Tailscale（强依赖）

远程 overlay / MagicDNS / Gist 主地址依赖 Tailscale。安装包 **不进 Git**（Windows MSI ~165MB、Android APK ~103MB 超 GitHub 单文件上限），仓库内是清单 + 拉取脚本：

```powershell
.\scripts\fetch-tailscale.ps1          # Win + Mac + Android
.\scripts\fetch-tailscale.ps1 -Platform windows
```

说明与平台安装方式：[`third_party/tailscale/README.md`](third_party/tailscale/README.md)

统一 Gist（hub + mesh-node）：  
https://gist.github.com/liangweihao/9c451f5315e8ad3df19b38e0c143be63  

- 顶层 `service` / `primary` / `endpoints`：兼容原 LHub 读取方式  
- `services.hub` / `services.mesh_node`：两端服务详情  

本地缓存：`data/host-gist.id`。跳过同步：`.\start.ps1 -SkipGist`。  
Hub 可用环境变量：`LHUB_PORT`（默认 8765）、`LHUB_TOKEN`（默认 `lhub`）。

常用参数：

```powershell
.\start.ps1 -Role both -Name home-server -Port 9700
.\start.ps1 -Background
.\start.ps1 -Role worker -Registry http://home-pc:9700 -Name studio
```

## 手动构建

```bat
go build -o bin\mesh-node.exe .\cmd\mesh-node
bin\mesh-node.exe --role both --bind 0.0.0.0 --port 9700 --name home-server
```

## HTTP

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/health` | 存活 |
| GET | `/v1/capabilities` | 能力广告 |
| GET/POST | `/v1/api/echo` | 首刀 echo |
| POST | `/v1/ssr/scripts/publish` | 发布剧本（JSON：id/name/notes/tags/version/source） |
| GET | `/v1/ssr/scripts` | 已发布列表（每项含 latestVersion） |
| GET | `/v1/ssr/scripts/{id}` | 单剧 meta |
| GET | `/v1/ssr/scripts/{id}/download` | 下载源码（`?version=` 可选，默认最新） |
| GET | `/v1/ssr/scripts/{id}/releases` | 发布记录 |
| DELETE | `/v1/ssr/scripts/{id}` | 删除整剧（含全部版本） |
| DELETE | `/v1/ssr/scripts/{id}/releases/{ver}` | 删除单个版本 |
| GET | `/v1/nodes` | 节点目录 |
| POST | `/v1/heartbeat` | 心跳 |
| DELETE | `/v1/nodes/{id}` | 退役 |

旧版若有 `data/registry.json`，首次启动会自动迁入 SQLite，并改名为 `registry.json.migrated`。
