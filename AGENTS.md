# AGENTS.md — Lumina

先读 `HANDOFF.md`（架构、环境、数据路径、当前状态）与 `README.md`。

## 构建与验证

```powershell
go vet ./...
go test ./...
.\build.ps1                                  # 生产版 bin\Lumina.exe
go build -o bin\Lumina-dev.exe .            # 开发版
.\bin\Lumina-dev.exe -dev -web .\web -port 5174
.\bin\Lumina.exe -selfcheck                 # Windows/WebView2 诊断
```

- `assets/ffmpeg.exe.gz`、`assets/ffprobe.exe.gz` 通过 `go:embed` 打进主程序（gzip，EXE 约 64.5 MB），构建时必须在位；运行时首次解压到 %LOCALAPPDATA%\Lumina\tools。
- UI 为原生 HTML/CSS/JS，无前端构建步骤；改 `web/` 后开发模式刷新即可。
- 生产版是单窗口 Wails + WebView2；不要引入对外 HTTP 服务（内部 loopback 仅用于媒体流/SSE，随机端口 + token）。

## 修改约定

- 保持单文件交付；在纯 Go/libav 引擎达到同等兼容性前，不要移除内嵌 ffmpeg。
- 设置新增字段：同时更新 `internal/config` 默认值/规范化、`internal/server` 的 sanitize、前端 i18n（至少英文/简中/繁中）。
- 用户数据路径（`%APPDATA%\Lumina`、`%LOCALAPPDATA%\Lumina`）不要随意改名；改名需迁移逻辑。
- 大改前先提交 Git；当前仓库可能仍无初始提交。
- Windows 10 兼容：避免 Win11 专属 API/CSS；新增系统 API 时提供回退或版本判断。
- 托盘菜单文案由 `internal/tray/labels_gen.go` 提供，覆盖全部 37 种语言；语言设置变更后通过 `Store.OnChange` → `SetLabels` 立即生效。修改 `tray.*` 翻译后需重新生成该文件。
- **版本规则（必须遵守）**：`AppVersion`（`internal/config/config.go`）格式为 `MAJOR.MINOR.BUILD`，界面显示时版本号前一律加 `V`（如 `Lumina V1.1`、`V1.1.4`）；每次更新必须 `BUILD +1`；有功能变化时 `MINOR +1`；新增/大改模块时 `MAJOR +1`。标题栏/窗口标题只显示 `Lumina VMAJOR.MINOR`（`AppVersionShort()`），关于页显示完整 `VMAJOR.MINOR.BUILD` 与构建日期（`AppBuildDate`，`build.ps1` 通过 `-ldflags "-X prismplayer/internal/config.AppBuildDate=yyyy-MM-dd"` 注入）；`installer/main.go` 的 `appVersion` 同步更新。
- **首次启动默认**：界面风格默认 `win11`；语言默认跟随系统（`language=""`），`config.SystemLanguage()` 无法识别时回落 `en`。
- 全屏、悬浮窗、托盘、媒体库多选、音效环境、URL 内嵌解析均有既有实现，修改后请回归这些路径。

## 测试重点

1. `go test ./...`（config/library/media/ffmpeg）。
2. 开发模式 Playwright：照片页（缩略图、查看器缩放/瓦片、EXIF 面板编辑）、导入、长按多选/移除/恢复、音效切换（音频+视频）、全屏控件隐藏/唤醒、语言切换后视觉器、URL 网页内嵌媒体。
3. 生产版：启动、托盘最小化后悬浮窗、后台播放、内嵌 ffmpeg 解包/转码、`-selfcheck`。
4. Windows 10 真机（若可用）：`-selfcheck` + 基本播放/全屏/托盘。
