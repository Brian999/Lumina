# Lumina — 项目交接说明（HANDOFF）

> 本文件用于把项目迁移到另一台 Windows 电脑并在 opencode 中继续开发。先读本文件，再看 README。

## 1. 环境要求（目标机器）

| 依赖 | 版本/说明 |
|---|---|
| Windows | 10 1809+ x64（Windows 11 亦可） |
| Go | 1.27.5（与 `go.mod` 一致）；`D:\Local\go\bin\go.exe` 或 PATH 中可找到 |
| WebView2 | Microsoft Edge WebView2 Runtime（Win11 自带；Win10 缺失时程序会提示并可跳转下载） |
| PowerShell | 5.1+，用于 `build.ps1` |
| Node.js | 可选，仅 `scripts/translate.mjs`（翻译生成工具）需要 |
| Git | 可选但强烈建议 |
| C 工具链 | **仅 D 方案（cgo 静态 libav）需要**：w64devkit/MinGW + 静态 FFmpeg 8.x 库，当前未完成 |

## 2. 目录与构建

```
main.go                  Wails 入口/单实例/托盘/悬浮窗/全屏/平台检查
internal/                后端
  config/                设置、路径、37 语言标准化
  library/               索引、扫描（含低优先级后台扫描、排除列表、目录封面）
  media/                 播放计划、转码缓存、URL/网页内嵌媒体解析、字幕
  ffmpeg/                定位/内嵌解包/探测/转码/封面/硬件检测
  server/                HTTP API、SSE、静态资源
  overlay/               原生悬浮播放控件（GDI + Layered Window）
  tray/                  系统托盘图标与菜单
  platform/              Windows 10 + WebView2 启动预检、selfcheck
  winstate/              主窗口可见/最小化状态轮询
web/                     原生 HTML/CSS/JS（无构建步骤）
assets/                  ffmpeg.exe.gz / ffprobe.exe.gz（gzip 内嵌进主程序，构建必需）
  bgm/                   slideshow BGM *.ogg（内嵌进主程序，scripts/musicgen.py 生成）
testdata/                示例媒体（可选）
scripts/translate.mjs    翻译生成工具（可选）
build.ps1                生产构建脚本
build-installer.ps1      简易安装包构建脚本（内嵌 Lumina.exe，产物 dist\Lumina-Setup.exe）
installer/               安装/卸载程序源码（独立 Go 模块）
```

构建（在项目根目录）：

```powershell
# 生产版（单文件，内含 ffmpeg/ffprobe）
.\build.ps1
# 等价命令
go build -tags desktop,production -ldflags "-H windowsgui -s -w" -o bin\Lumina.exe .

# 开发模式（浏览器访问 UI，不带 WebView2 窗口）
go build -o bin\Lumina-dev.exe .
.\bin\Lumina-dev.exe -dev -web .\web -port 5174

# 简易安装包（需先完成生产版构建）
.\build-installer.ps1            # 产物 dist\Lumina-Setup.exe
# 静默测试：Lumina-Setup.exe -silent -dir <目录> -nolaunch -noshortcuts
# 卸载：<目录>\Uninstall.exe -uninstall -silent
```

安装包安装到 `%LOCALAPPDATA%\Programs\Lumina`，建桌面/开始菜单快捷方式与 HKCU 卸载项，卸载保留 `%APPDATA%\Lumina` 数据。

注意：`assets\ffmpeg.exe.gz`、`assets\ffprobe.exe.gz` 是构建输入（`go:embed`，约 50 MB），缺失会构建失败；`build.ps1` 可在只有原始 exe 时自动压缩。首次启动解压到 `%LOCALAPPDATA%\Lumina\tools`（约 1 秒），运行时不需要 assets。

## 3. 运行与自检

```powershell
.\bin\Lumina.exe                 # 正常启动
.\bin\Lumina.exe -selfcheck      # 写 %TEMP%\lumina-selfcheck.txt（Windows 版本 / WebView2）
.\bin\Lumina.exe -screeninfo     # 工作区与 DPI
```

数据位置（不随项目复制）：

- 设置/媒体库：`%APPDATA%\Lumina\settings.json`、`library.json`
- 内置工具：`%LOCALAPPDATA%\Lumina\tools\`
- 转码缓存：`%LOCALAPPDATA%\Lumina\cache\`
- 封面缓存：`%LOCALAPPDATA%\Lumina\art\`

**迁移到新机器建议不要复制这些目录**（library 里是旧机器路径）；在新机器重新「添加文件夹」并扫描即可。settings 可手动迁移语言/音效等偏好。

## 4. 测试

```powershell
go vet ./...
go test ./...        # config / library / media / ffmpeg
```

UI 端到端（推荐）：

```powershell
.\bin\Lumina-dev.exe -dev -web .\web -port 5174
# 用 opencode 的 Playwright/浏览器打开 http://127.0.0.1:5174/
```

已覆盖：导入、长按多选与移除/恢复、音效切换（音频+视频）、URL 直链与网页内嵌媒体、全屏控件自动隐藏与唤醒、语言切换后视觉器、悬浮窗仅最小化显示、托盘恢复、内嵌 ffmpeg 转码。

## 4.1 照片管理

照片扫描（含 RAW/HEIC/PSD 内嵌预览提取、EXIF 解析）、按文件夹分组、全局搜索、画布查看器（缩放/平移/键盘/触摸）、超大图分块拉取 + 缩略图/预览/瓦片缓存、EXIF 查看与元数据非破坏性编辑。缓存位于 `%LOCALAPPDATA%\Lumina\photos`。

## 4.1.1 幻灯片背景音乐

- 6 首中国古典乐器原创曲目（恬静/安逸/轻快/愉悦/紧张/喜庆），由 `scripts/musicgen.py` 用 numpy 合成、ffmpeg 编码为 Ogg Vorbis，位于 `assets/bgm/*.ogg`，经 `//go:embed` 内嵌进 `Lumina.exe`，安装包自动包含。
- 元数据在 `internal/bgm/bgm.go`；`/api/bgm/{id}` 同时注册在根 Handler（开发）与 MediaHandler（生产，需 token，支持 Range）；`/api/bootstrap` 返回 `bgm` 列表。
- 设置字段：`photoBgmMode`（off/single/list）、`photoBgmTrack`、`photoBgmTracks`（空=全部）、`photoBgmVolume`（0–100）；查看器音乐按钮弹出面板可切换与勾选，前端 `photos.js` 用隐藏 `<audio id="pvBgmAudio">` 播放，带淡入淡出、单曲/多曲循环、暂停恢复与状态行高亮。
- 测试要点：`window.__prism.photoBgm()` 可查看当前模式/曲目/时间/音量；修改 `pvBgmAudio.currentTime = duration - 0.3` 可验证多曲自动切歌。

## 4.1.2 界面风格、启动画面与播放条状态

- 界面风格：`uiStyle` 可为 `macos | ubuntu | win11 | vista | win32`（首次启动默认 win11），顶栏调色板按钮 `#btnStyle` 点击循环切换，设置 → 通用也可选择；CSS 通过 `html[data-style="..."]` 覆盖变量与关键组件样式，风格选择写入 settings.json。语言首次启动跟随系统，无法识别时回落 en。
- 版本：当前 `V1.2.0`（`MAJOR.MINOR.BUILD`，显示前缀 V）；标题栏/窗口标题显示 `Lumina V1.2`；关于页显示完整版本 `V1.2.0` 与构建日期（`AppBuildDate`，`build.ps1` 自动注入当日日期）。每次更新 BUILD+1，功能变化 MINOR+1，大模块变化 MAJOR+1。
- 启动画面：`index.html` 静态 `#splash`（标识、版本、声明摘要、开发者与邮箱），`boot()` 立即 `signalReady()` 显示窗口，约 1.9s 后淡出；`DISCLAIMER.md` 与关于页声明已改为更严谨的“按现状提供 / 责任限制 / 本地处理 / 备份建议”表述。
- 播放条禁用状态：`updatePlayerUI()` 按 `player.queue.length`、`player.entry`、`player.duration` 自动设置播放/上下一首/分享/全屏按钮 `disabled` 与进度条 `.disabled`，无媒体时呈禁用样式且不可触发。
- 路由/专辑修复：`albumKey()` 改为 `album:<encodeURIComponent(artist)>|<encodeURIComponent(album)>`，避免 NUL 分隔符在 HTML 属性中变成 U+FFFD 导致专辑点击/播放按钮失效；歌手路由改为 `{name:"artist", artist}`，修复歌手点击无反应。
- 语言菜单修复：`openLanguageMenu()` 的 outside `mousedown` 监听在菜单关闭时正确清理（并处理旧监听），修复第一次切换后再次点击语言无反应；`scripts/translate.mjs` 补齐 37 种语言缺失键。

## 4.2 分享与文件关联

- 分享：`internal/share` 使用 Win32 CF_HDROP 把文件放入剪贴板，文本链接用 CF_UNICODETEXT；入口在条目右键菜单、播放条分享按钮、照片查看器。
- 文件关联：`internal/assoc` 按当前用户写 HKCU\Software\Classes、Capabilities、RegisteredApplications，并触发 SHChangeNotify；设置 → 文件关联可逐项选择/取消。
- 品牌：Lumina（原 mPlayer），标志为黑曜石玻璃圆角方块上的折射玻璃播放棱镜（青/粉/琥珀三色色散 + 三段式光圈环），`web/logo.svg` 与 `scripts/logogen.go` 数学渲染的 `app-512.png` / `app.ico` / `rsrc.syso` 保持同一视觉；旧数据目录 mPlayer/PrismPlayer 首次启动自动迁移到 Lumina。

## 5. 当前状态（2026-12-15）

已完成：单文件构建（含 6 首内嵌 BGM，EXE 约 70.7 MB）、内嵌 ffmpeg/ffprobe、37 语言、托盘+后台播放、悬浮播放控件（透明度/关闭开关）、全屏（覆盖任务栏、控件自动隐藏）、媒体库长按多选移除（不删磁盘/隐藏列表/恢复）、16 种音效环境、URL 网页内嵌媒体解析、目录封面回退、Windows 10/WebView2 预检、后台低优先级扫描、照片查看器（窗口控制/全屏/slideshow 全屏与控件自动隐藏/特效记忆）、幻灯片 BGM（静音/单曲/多曲循环、音量、暂停恢复与持久化；6 首 AI 合成中国古乐器曲目内嵌）、关于页开发者信息与免责声明（中文环境显示“布龙”，其它语言显示“Brian”）、简易安装包 `dist\Lumina-Setup.exe`、界面风格切换（macOS/Ubuntu 26.04 Wanyer/Windows 11/Vista/3.2）、启动 Splash 与完善声明、播放条无媒体禁用态、专辑/歌手入口与语言菜单修复。

稳定性/性能加固：`winstate` 回调只注册一次（修复长时间运行崩溃）；日志写入 `%LOCALAPPDATA%\Lumina\logs\lumina.log`（4 MB 截断）；HTTP panic recover 中间件与前端错误上报 `/api/client-log`；扫描并发按 CPU 2–8 自适应；照片 ffmpeg 渲染并发 2–4 自适应且可随请求取消；配置保存重命名重试；低内存时跳过预加载并在关闭查看器时清缓存。

已知限制：

- 悬浮窗位置不持久化（重启回右下角）。
- Windows 10 真机尚未验收（当前开发机为 Win11；已加 `-selfcheck`、1809 build 17763 版本守卫与运行时守卫）。已用无头浏览器在 520×380 至 3840×2160 逻辑视口、5 种界面风格、深/浅主题与 125%/150% 字体缩放下通过布局审计；Win10 真机需在有镜像的虚拟机/实体机完成最终验收。
- D 方案（cgo 静态链接 libav，彻底取消子进程）尚未开始实现；当前发行版使用内嵌 ffmpeg 引擎。

## 6. D 方案（后续大工程）

目标：单 exe、无子进程。前置：w64devkit/MinGW、FFmpeg 8.x 静态库（GPL，含 x264）、`go-astiav`、CGO。阶段：M0 Engine 接口抽象 → M1 libavformat 探测 → M2 转码/硬件编码 → M3 字幕/网络流 → M4 移除内嵌 CLI。详见会话记录与 README。

## 7. opencode 会话上下文

迁移包内包含 `opencode-session.json`（当前会话完整导出，约 19 MB），可在新机器恢复对话历史：

```powershell
opencode session import .\opencode-session.json --directory D:\forDemo\mplayer
```

- 导入后是一个可查看的历史会话；它记录需求、决策、修复过程与工具输出，便于继续推进，但不保证恢复终端进程或旧路径状态。
- 若要把该文件发给外部或提交到公开仓库，建议先重新导出并加 `--sanitize` 脱敏：
  `opencode session export <sessionID> --sanitize > sanitized.json`
- 另外 `AGENTS.md`、`HANDOFF.md` 是新会话必读的项目约定，即使不导入会话也足够接手。

## 7. 迁移方式（二选一）

### A. Git（推荐，需处理大文件）

```powershell
git init
git add .
git commit -m "Lumina: initial import"
# assets 约 139 MB，GitHub 普通仓库限制 100 MB/文件：
git lfs install
git lfs track "assets/*.exe"
git add .gitattributes
git commit -m "track ffmpeg assets with LFS"
git remote add origin <仓库地址>
git push -u origin master
```

目标机器：`git clone` → 按第 2 节构建。若不用 LFS，把 `assets/` 通过网盘/U 盘单独拷贝，仓库里可忽略它（自行在 `.gitignore` 加 `assets/`，构建前放回）。

### B. 压缩包

把项目根目录打包（排除 `.git`、`bin`、`.playwright-mcp`、`testdata` 中的超大 4K 样片），目标机器解压后用 opencode 打开该目录；`bin\Lumina.exe` 可选单独拷贝（约 153 MB）用于免构建运行。

## 8. 在 opencode 中继续

1. 打开项目文件夹（`D:\forDemo\mplayer` 或新路径）。
2. 让 opencode 先读 `HANDOFF.md`、`README.md`、`AGENTS.md`（若存在）。
3. 先跑 `go test ./...` 和 `-selfcheck` 确认环境。
4. 开发时用 `-dev` 模式 + Playwright 回归；生产构建用 `build.ps1`。
5. 大改动前先 `git` 提交，避免丢失当前可发行状态。


## 9. V1.2.0 变更摘要

- 媒体引擎：首次启动内置 ffmpeg 自动解压到 `%LOCALAPPDATA%\Lumina\tools`；若内置/本地引擎不可用或用户在设置中点击“重新安装 / 修复”，后台自动下载对应系统架构的最新版 ffmpeg/ffprobe 到 `tools\auto`，校验可执行后热切换并持久化路径；设置页仅显示就绪/进度/重试，无需用户查找文件。支持 `LUMINA_ENGINE_URL` 环境变量覆盖镜像源。
- 音频与视频共用同一 Web Audio 处理链（10 段均衡器 + 音效空间预设）；视频播放界面右上角新增均衡器按钮，可直接切换音效、内置/自定义均衡器预设并保存新预设。
- 自定义均衡器预设保存完整参数（10 段曲线、前级、平衡、单声道、限幅器），兼容旧版仅保存频段数组的 settings.json；设置保存接口修复了自定义预设删除后 map 合并残留的问题。
- 播放列表：修复空列表 API 返回 null、右键菜单被分享菜单覆盖、菜单点击被 mousedown 关闭、播放列表页“+”无效、无法从播放列表移除、超过 8 个列表不可选等问题；新增播放列表随机播放与多种边界校验；补充 Go 单测。
- 常用位置新增 Windows“图片”（Pictures）已知文件夹（通过注册表解析本地化/OneDrive 重定向路径）。
- 其他修复：长按多选松手被取消、随机播放关闭 shuffle、视图模式切换无效、行高亮不更新、弹窗按钮本地化与 ESC 层级、RTL 布局镜像、设置中“跟随系统”选项、设置照片计数、关于页文案、Now Playing 全屏按钮状态与单曲循环角标、队列右键菜单、菜单打开时快捷键误触、播放列表长名称省略、选歌搜索无结果提示。
