# mesh-node-runtime

Tailscale 网格上的 **电脑节点服务器**（**Go**）：薄控制面 + 可插能力。低内存常驻。

默认端口族 **9700+**。节点目录用 **SQLite**（`data/registry.db`，WAL）。

## 资源目录

媒体等资源默认落在 **`E:\Resource`**（可用环境变量 `MESH_NODE_RESOURCE_DIR` 改）：

| 路径 | 用途 |
|------|------|
| `E:\Resource\music\` | 音频曲库（`/media/` · `/api/tracks`） |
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
```

脚本会自动：

1. 把 Go 加进 PATH（若已安装）  
2. 设置 `GOPROXY=https://goproxy.cn,direct`（未设置时）  
3. 用 Tailscale MagicDNS/IP 填 `MESH_NODE_ADVERTISE_HOST`  
4. 结束旧的 `mesh-node`；若 9700 被占则尝试 9701–9704（只强杀自己的进程）  
5. 源码有变更才重新 `go build`  
6. 前台启动（加 `-Background` 可后台）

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
| GET | `/v1/nodes` | 节点目录 |
| POST | `/v1/heartbeat` | 心跳 |
| DELETE | `/v1/nodes/{id}` | 退役 |

旧版若有 `data/registry.json`，首次启动会自动迁入 SQLite，并改名为 `registry.json.migrated`。
