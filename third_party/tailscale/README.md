# Tailscale 客户端（本节点依赖）

`mesh-node-runtime` 的远程可达地址默认走 **Tailscale overlay**（MagicDNS / `100.x`）。  
服务器机、Mac、Android 都应安装并登录同一 Tailnet。

## 为什么安装包不直接进 Git

| 包 | 大约体积 | GitHub 单文件上限 |
|----|----------|-------------------|
| Windows amd64 MSI | ~165 MB | 100 MB |
| Android universal APK | ~103 MB | 100 MB |
| macOS pkg | ~22 MB | 可过，但仍偏大 |
| Windows setup.exe（在线引导） | ~1 MB | 可过 |

因此仓库只保留 **清单 + 拉取脚本**；安装包下载到本目录的 `packages/`（已 gitignore）。

使用受 [Tailscale Terms](https://tailscale.com/terms) 约束；请从官方 `pkgs.tailscale.com` 获取。

## 拉取安装包

在仓库根目录：

```powershell
.\scripts\fetch-tailscale.ps1
# 只要 Windows：
.\scripts\fetch-tailscale.ps1 -Platform windows
# 改跟官方 latest（会改写本地文件名到 pinning 版本）
.\scripts\fetch-tailscale.ps1 -UseLatest
```

完成后目录示例：

```
third_party/tailscale/packages/
  tailscale-setup-1.106.4-amd64.msi
  tailscale-setup-1.106.4.exe
  Tailscale-1.106.4-macos.pkg
  tailscale-android-universal-1.106.4.apk
```

## 安装

| 平台 | 建议 |
|------|------|
| **Windows（本机服务器）** | 双击 `packages\*.msi`，或运行小体积 `*.exe` 在线安装；登录同一账号/tailnet |
| **macOS** | 打开 `*.pkg`，或 [Download mac](https://tailscale.com/download/mac) / App Store |
| **Android** | 优先 [Google Play](https://play.google.com/store/apps/details?id=com.tailscale.ipn)；离线可装 `*.apk`（需允许未知来源） |

官方总入口：https://tailscale.com/download  

版本钉扎见同目录 `manifest.json`（当前 pin：`1.106.4`）。

## 启动时检测

`start.ps1` / `start.bat` 会检查：

1. 是否已安装 Tailscale CLI  
2. 是否已拿到 overlay IP（`100.x`）

未安装或未登录时会 **提示**，并可选择打开本机安装包 / 下载页。跳过检查：

```powershell
.\start.ps1 -SkipTailscaleCheck
```
