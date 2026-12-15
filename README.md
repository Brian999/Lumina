# Lumina

一个使用 **Go + WebView2** 构建的 Windows 原生音视频播放器，界面遵循 macOS 设计语言（Sequoia / Music.app 风格）。单文件 exe，无 Electron、无浏览器安装依赖（Windows 11 自带 WebView2）。

## 功能

- **导入体验**：全新的「添加媒体」面板——拖放文件夹、系统文件夹建议（音乐/视频/下载）、选择文件夹、打开文件、添加链接；导入时显示实时进度、当前文件与完成摘要，可随时取消。
- **长按多选**：在歌曲/视频上长按（触摸或鼠标）或 Ctrl+点击进入多选，可批量「从媒体库移除」，只改索引不删磁盘文件；设置 → 音乐文件夹提供「恢复已隐藏的媒体」。
- **媒体库**：添加音乐 / 视频文件夹，自动递归索引；读取标题、艺人、专辑、年份、音轨、封面、时长、码率、分辨率、内嵌字幕；支持增量扫描、扫描进度与取消。
- **播放**：播放 / 暂停、上一首 / 下一首、进度拖动、缓冲显示、音量、静音、倍速（0.5×–2×）、随机、单曲循环 / 列表循环、断点续播、播放队列（添加、插播、移除、清空）；视频解码器可选（自动/软件/D3D11VA/Intel QSV/NVIDIA NVENC/AMD AMF），自动优先硬件加速并持久保存。
- **音频效果**：10 段图示均衡器（31 Hz – 16 kHz）、前置放大、左右平衡、限幅器、12 组内置预设（平直、原声、低音增强、古典、舞曲、电子、嘻哈、爵士、流行、摇滚、高音增强、人声增强等），并支持保存 / 删除自定义预设；全部实时生效并持久化。
- **音效环境**：音乐厅、高保真、电影院、教堂、客厅、演唱会、纯净人声、摇滚、乡村、重金属、说唱、浴室、车内、地下室、夜店等预设，音乐与视频共用；使用程序化合成的空间脉冲，不依赖外部音频资源。
- **可视化**：6 种可切换效果——经典频谱、LED 电平、霓虹波形、轨道光环、极光丝带、示波器；均支持对数频段、峰值/粒子/光晕与自适应布局，在「正在播放」右上角或设置中随时切换并记忆。
- **字幕**：内嵌字幕轨（SRT / ASS / SSA / WebVTT / mov_text 等，经 ffmpeg 转换）、同名字幕文件自动匹配（含 `Subs` / `Subtitles` 子目录）、手动加载外部字幕、字幕开关、±0.5 s 微调、字号 / 颜色 / 背景 / 位置可调；GBK / Big5 编码自动识别。
- **格式**：借助 ffmpeg 解码几乎所有常见格式（MP3、FLAC、WAV、M4A/AAC、OGG/Opus、WMA、APE、AIFF、DSD、ALAC、AC3、DTS、MKV、MP4、AVI、MOV、WMV、FLV、WebM、TS、MPEG、RMVB、3GP……）。WebView2 可直接播放的格式零转换直通；其余格式首次播放时自动转封装 / 转码并缓存（带进度提示），之后秒开。
- **网络播放**：支持 http(s) 直链与流媒体（HLS / DASH / RTSP / RTMP / MMS 等，经 ffmpeg 代理或实时转码），可直接粘贴 URL 播放；粘贴普通网页地址时会自动解析其中的 `<video>/<audio>/<source>`、OpenGraph/Twitter 媒体标签、HLS 链接与 JSON-LD `contentUrl`，直接播放网页内嵌的音视频；直播流自动识别。
- **多语言**：支持 37 种语言/地区——English、简体中文、繁體中文、日本語、한국어、Español、Português (Brasil)、Русский、Deutsch、Français、Italiano、Nederlands、Polski、Türkçe、Українська、Svenska、Dansk、Norsk、Suomi、Čeština、Slovenčina、Magyar、Română、Български、Ελληνικά、Hrvatski、Српски、العربية、עברית、فارسی、हिन्दी、বাংলা、ไทย、Tiếng Việt、Bahasa Indonesia、Bahasa Melayu、Català。默认跟随 Windows 显示语言；选择后持久保存并全量切换，阿拉伯语/希伯来语/波斯语自动启用 RTL 布局；标题栏的「地球」图标可随时下拉切换语言。
- **窗口切换**：播放条右侧的展开按钮（⌃）与「正在播放」左上角的「资料库」胶囊按钮可双向切换，`Esc` 随时返回；视频影院模式同样提供「返回资料库」按钮，并支持 `Esc` / 双击全屏。
- **托盘与后台播放**：最小化/关闭窗口后驻留系统托盘，音乐与视频继续在后台播放；托盘菜单可显示主窗口、播放/暂停、上一首/下一首、开关悬浮控件与退出；托盘菜单文本跟随界面语言（全部 37 种语言，切换语言后即时更新）。
- **悬浮播放控件**：播放时桌面右下角浮出置顶小面板，显示标题、字幕、进度与播放/上一首/下一首/关闭按钮；鼠标移入自动变透明，「设置 → 播放」可调透明度，也可通过托盘菜单或面板关闭按钮随时关闭。
- **后台低优先级导入**：软件运行期间按设定间隔（5–120 分钟）自动扫描曲库目录，线程优先级降到最低、单线程探测并在文件间让出 CPU，新文件自动入库；「设置 → 音乐文件夹 → 立即扫描」可手动触发。
- **全屏播放**：按 `F`/点击展开按钮进入真全屏，窗口置顶覆盖整个屏幕（含 Windows 任务栏），隐藏标题栏、侧栏、播放条，只留画面；3 秒无操作自动隐藏控制条与鼠标指针，移动鼠标或按键恢复；`Esc`、`F` 或「退出全屏」按钮退出。
- **全屏播放**：按 F/点击展开按钮进入真全屏，窗口置顶覆盖整个屏幕（含 Windows 任务栏），隐藏标题栏、侧栏、播放条，只留画面；3 秒无操作自动隐藏控制条与鼠标指针，移动鼠标或按键恢复；Esc、F 或「退出全屏」按钮退出。
- **全屏播放**：按 `F` 或点击展开按钮进入真全屏，窗口置顶覆盖整个屏幕（含 Windows 任务栏），隐藏标题栏、侧栏、播放条，只留画面；3 秒无操作自动隐藏控制条与鼠标指针，移动鼠标或按键恢复；`Esc`、`F` 或「退出全屏」按钮退出。
- **分享**：媒体条目右键、播放条分享按钮与照片查看器均可「复制文件到剪贴板」（可直接粘贴到聊天/邮件）、复制文件路径或复制链接（网络播放地址或 file:// 链接）。
- **文件关联**：设置 → 文件关联可按音频/视频/图片逐项勾选，注册到当前用户的默认应用与「打开方式」列表，也可一键取消全部关联；Windows 10/11 对已有默认程序的类型可能仍需在系统设置中确认一次。
- **照片查看**：缩放范围支持到 500%，顶栏提供一键 Fit 与 1:1；超大图自动切换为可见区域分块解码并缓存。
- **照片幻灯片**：15 种转场、2/4/6/10 秒间隔、自动进入全屏、控件无操作自动隐藏、转场选择记忆；内置 6 首 AI 生成的中国古典乐器背景音乐，可静音、单曲循环或多曲循环并记忆。
- **界面与风格**：无边框窗口 + 圆角、毛玻璃侧栏、品牌标识与「正在播放」大封面视图、视频影院模式；顶栏风格按钮一键循环切换 **macOS / Ubuntu 26.04 Wanyer / Windows 11 / Windows Vista / Windows 3.2** 五种界面风格（可在设置 → 通用中直接选择），并支持深色 / 浅色 / 跟随系统配色、窗口几何记忆、拖拽文件播放、系统媒体键 / SMTC 集成。
- **启动画面与无障碍状态**：启动时显示带品牌标识、版本、作者与精简声明的 Splash；未选择媒体时播放条上的播放 / 上下一首 / 进度 / 分享 / 全屏等不可用控件呈禁用状态。
- **搜索**：按标题 / 艺人 / 专辑 / 流派 / 路径即时搜索，结果分组展示。

## 免费与开发者

Lumina 是**完全免费**的软件：可自由使用与分发，不收取任何费用，无广告、无订阅、无任何隐藏收费。

- 开发者：**Brian / 布龙**
- 联系邮箱：brianwsun@gmail.com

**使用声明**

- Lumina 由 AI 辅助生成与维护，按“现状”及“现有”状态提供，不附带明示或默示的保证。
- 在适用法律允许的最大范围内，开发者不对因使用或无法使用本软件而产生的间接、附带、特殊或后果性损失承担责任；本声明不排除或限制依适用法律不得排除或限制的责任。
- 媒体文件仅在本机处理，不会上传；建议您自行备份重要媒体，并遵守适用于您的法律法规。

完整声明见 `DISCLAIMER.md`，也可在启动画面与「设置 → 高级 → 关于」中查看摘要。

## 照片管理

- 支持常见格式：JPEG、PNG、WebP、GIF、BMP、TIFF、SVG、ICO、AVIF、HEIC/HEIF、PSD/PSB，以及相机 RAW（DNG、CR2、CR3、NEF、ARW、ORF、RW2、PEF、RAF、SRW 等）。
- RAW/HEIC 等浏览器无法直接解码的格式会提取文件内嵌的高质量 JPEG 预览；PSD 读取合成图；SVG 直接由系统 WebView2 渲染。
- 照片页按文件夹（相册）分组，支持全局搜索（标题、路径、相机、镜头、描述、关键词）。
- 查看器：画布平移/缩放（滚轮、双击、触摸双指）、上一张/下一张、键盘 ←/→/Esc/+/-/0/1；先加载 2560px 缓存预览，放大到超过预览分辨率时只对可见区域按块（512px）调用后端裁剪缓存，降低超大图内存占用。
- EXIF 面板：格式、尺寸、文件大小、相机、镜头、拍摄时间、曝光、光圈、ISO、焦距、GPS；可编辑标题、描述、作者、版权、关键词、评分（非破坏性保存到媒体库索引，不改原文件）。
- 缩略图（480px）、预览图（2560px）、按块瓦片均缓存到 `%LOCALAPPDATA%\Lumina\photos`。

## 幻灯片背景音乐

Lumina 内置 6 首原创背景音乐，全部由 AI 程序化作曲并以中国古典乐器音色逐样本合成（`scripts\musicgen.py`，无外部采样或第三方录音），编码为 Ogg Vorbis 后内嵌进 `Lumina.exe`，因此安装包自动包含、无需额外文件。

| 氛围 | 曲名 | 使用音色 |
| --- | --- | --- |
| 恬静 | 松风入弦 | 古筝 · 箫 |
| 安逸 | 云水闲居 | 古琴 · 笛子 |
| 轻快 | 春溪跳珠 | 琵琶 · 笛子 · 木鱼 |
| 愉悦 | 花灯闹春 | 笛子 · 古筝 · 碰铃 |
| 紧张 | 夜雨惊弦 | 二胡 · 琵琶 · 堂鼓 |
| 喜庆 | 金狮贺岁 | 唢呐 · 锣鼓 · 古筝 |

- 照片查看器顶栏的音乐按钮提供：静音 / 单曲循环 / 多曲循环、勾选播放曲目、音量调节；所有选择写入 `settings.json` 持久保存。
- 单曲循环循环播放所选曲目；多曲循环按选中顺序自动切到下一首并循环。照片缩放/拖动、查看器切到后台或暂停幻灯片时音乐暂停，恢复播放后继续；停止幻灯片或关闭查看器时停止音乐。
- 幻灯片播放时，背景音乐面板打开期间不会自动隐藏控件；按 `Esc` 优先关闭音乐面板。
- 重新生成音频（需要 Python 3 + numpy 与 ffmpeg，默认使用 `%LOCALAPPDATA%\Lumina\tools\ffmpeg.exe`）：

```powershell
python scripts\musicgen.py
# 单首：python scripts\musicgen.py --only serene,tense
# 指定 ffmpeg：python scripts\musicgen.py --ffmpeg C:\path\to\ffmpeg.exe
```

输出到 `assets\bgm\*.ogg`，重新执行 `build.ps1` 后会嵌入程序；安装包 `Lumina-Setup.exe` 随之更新。

## 品牌

**Lumina** — 图片、音乐、视频管理与查看。标志是一块深空黑曜石玻璃圆角方块中的 **折射玻璃播放棱镜**：青 / 粉 / 琥珀三色光池与色散光晕从棱镜边缘透出，外圈三段式光圈环呼应镜头与三种媒体；棱镜带玻璃倒角、锐利高光、立体厚度与细微胶片颗粒。同一套视觉已用于 `web/logo.svg`、`app-512.png`、`app.ico`、`rsrc.syso`，覆盖窗口 / 任务栏 / 托盘图标、侧栏品牌、空库页、关于页与安装包。

重新生成位图图标（512 PNG + 多尺寸 ICO）：`go run scripts\logogen.go`，随后重新生成 `rsrc.syso`（见 `build-installer.ps1` 中的 `rsrc` 调用）并执行 `build.ps1` / `build-installer.ps1`。

## 系统要求

- Windows 10 1809（x64）或更高版本（Windows 11 完全支持）。
- Microsoft Edge WebView2 运行时（Windows 11 自带；Windows 10 若缺失，启动时会提示并可一键打开官方下载页）。
- 4 GB 内存；播放 4K/H.265 建议 8 GB。

程序启动时会检查 Windows 版本与 WebView2 运行时；不满足时显示原生提示并退出，不会白屏或闪退。

诊断：运行 `Lumina.exe -selfcheck`，结果写入 `%TEMP%\lumina-selfcheck.txt`（Windows 版本 / WebView2 状态）。

## 快速开始

1. 只需一个文件：`bin\Lumina.exe`。ffmpeg / ffprobe 已内嵌在程序内部，不需要任何外部 exe。
2. 双击运行即可。首次启动会把内置的解码工具解包到 `%LOCALAPPDATA%\Lumina\tools`（约 1 秒），之后直接复用。首次启动默认使用 **Windows 11 风格**，语言跟随系统（无法识别时使用英文）；可在顶栏风格按钮或设置中随时切换并记忆。
3. 点击左下角「添加文件夹」选择照片 / 音乐 / 视频目录；或点击右上角链接图标播放网络地址。

> 首次播放非直通格式时会进行一次转码，显示百分比进度；转码结果缓存在 `%LOCALAPPDATA%\Lumina\cache`，可在「设置 → 高级」中清理或调整上限。

## 示例素材

仓库内的 `testdata/` 目录包含若干测试音视频（含封面、内嵌字幕与外挂字幕），首次运行时可添加该目录体验全部功能，正式使用时请移除。

## 快捷键

| 按键 | 功能 |
| --- | --- |
| `Space` | 播放 / 暂停 |
| `←` / `→` | 后退 / 前进 5 秒（`Ctrl` 为 30 秒） |
| `↑` / `↓` | 音量 ±5% |
| `M` | 静音 |
| `S` / `R` | 随机 / 循环模式 |
| `F` | 打开「正在播放」 |
| `Esc` | 关闭浮层 / 退出影院模式 |
| `Alt+1…5` | 主页 / 歌曲 / 专辑 / 艺人 / 视频 |
| `Alt+P` | 播放全部歌曲 |
| `Ctrl+O` | 打开媒体文件 |
| `MediaPlayPause` 等 | 系统媒体键 |

## 构建

要求：Go 1.27+（go.mod 使用 1.27.5）、WebView2 Runtime（Windows 11 自带）、以及构建用的 `assets\ffmpeg.exe.gz` 与 `assets\ffprobe.exe.gz`（会被 `go:embed` 打入 Lumina.exe，运行时无需外部文件）。

版本号格式为 `MAJOR.MINOR.BUILD`，界面显示时前缀 `V`：标题栏/窗口标题显示 `Lumina VMAJOR.MINOR`，关于页显示完整版本 `VMAJOR.MINOR.BUILD` 与构建日期。`build.ps1` 会自动把构建日期写入 `AppBuildDate`；每次更新请按 `AGENTS.md` 规则升级版本号。

```powershell
.\build.ps1
```

或手动：

```powershell
go build -tags desktop,production -ldflags "-H windowsgui -s -w" -o bin\Lumina.exe .
```

开发模式（浏览器调试，无需打开窗口）：

```powershell
go build -o bin\Lumina-dev.exe .
.\bin\Lumina-dev.exe -dev -web .\web -port 5174
# 用浏览器打开 http://127.0.0.1:5174/
```

制作简易安装包（先完成上面的生产版构建）：

```powershell
.\build-installer.ps1
# 产物：dist\Lumina-Setup.exe（内嵌 Lumina.exe 单文件，约 66 MB）
```

安装包行为：安装到 `%LOCALAPPDATA%\Programs\Lumina`，创建桌面与开始菜单快捷方式，写入当前用户卸载项（可在 Windows「设置 → 应用」中卸载），安装完成后自动启动。支持静默参数：`Lumina-Setup.exe -silent -dir <目录> -nolaunch -noshortcuts`；卸载：`Uninstall.exe -uninstall -silent`（会结束正在运行的 Lumina，删除程序文件、快捷方式与卸载项，保留媒体库、设置与缓存）。

## 目录结构

```
main.go                  Wails 桌面启动、窗口、单实例、本地媒体服务
screen_windows.go        DPI / 工作区计算
internal/config          设置持久化、系统语言、路径
internal/library         媒体库索引、扫描、播放列表、封面
internal/media           ffmpeg 探测 / 转码缓存 / 字幕提取 / 播放计划
internal/server          HTTP API、SSE、媒体流、封面、字幕
web/                     前端（原生 HTML/CSS/JS，无构建步骤）
  css/app.css            全部样式（macOS 风格 + 响应式）
  js/                    模块：app, views, player, visualizer, subtitles, i18n…
bin/                     构建产物（只有 Lumina.exe）
dist/                    简易安装包 Lumina-Setup.exe
installer/               安装/卸载程序源码（独立 Go 模块，内嵌 Lumina.exe）
assets/                  构建时嵌入的 ffmpeg.exe.gz / ffprobe.exe.gz
  bgm/                   构建时嵌入的 6 首幻灯片背景音乐（*.ogg，scripts/musicgen.py 生成）
scripts/musicgen.py      背景音乐合成脚本（numpy + ffmpeg）
```

## 数据与隐私

- 设置与媒体库：`%APPDATA%\Lumina\`（`settings.json`、`library.json`）
- 内置解码工具：`%LOCALAPPDATA%\Lumina\tools\`
- 转码缓存：`%LOCALAPPDATA%\Lumina\cache\`
- 封面缓存：`%LOCALAPPDATA%\Lumina\art\`
- 所有数据仅保存在本机，不进行任何网络上报。网络访问仅发生在用户主动播放 URL 时。

## 第三方组件

- [Wails v2](https://wails.io/)（MIT）— 桌面窗口与 WebView2 集成
- [ffmpeg / ffprobe](https://ffmpeg.org/)（GPL v3 构建）— 解码、转码、探测与字幕转换。`assets` 中的 ffmpeg/ffprobe 为第三方 GPL 构建（内嵌发布），分发时请遵守其许可。
- Web Audio API、Canvas、WebVTT 由 WebView2 提供。

## 已知限制

- 仅支持 Windows 10/11（依赖 WebView2）。
- 位图字幕（PGS / VobSub）暂不支持文本化，可在后续版本中做烧录。
- 网络直播流不支持拖动进度（依赖源本身）。








