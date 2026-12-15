package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"prismplayer/internal/config"
	"prismplayer/internal/ffmpeg"
	"prismplayer/internal/library"
	"prismplayer/internal/media"
	"prismplayer/internal/overlay"
	"prismplayer/internal/platform"
	"prismplayer/internal/server"
	"prismplayer/internal/tray"
	"prismplayer/internal/winstate"
)

//go:embed all:web
var webAssets embed.FS

// The media toolchain ships inside Lumina.exe as gzip payloads (about 50 MB
// instead of 140 MB); no separate executables are needed next to the app.
//
//go:embed assets/ffmpeg.exe.gz
var ffmpegTool []byte

//go:embed assets/ffprobe.exe.gz
var ffprobeTool []byte

// Built-in slideshow BGM tracks (Ogg Vorbis, synthesised Chinese instruments).
//
//go:embed assets/bgm/*.ogg
var bgmAssets embed.FS

// desktopDialogs bridges the HTTP API to the native Wails dialogs. The Wails
// context only exists once the window has started, so it is stored separately.
type desktopDialogs struct {
	mu  sync.Mutex
	ctx context.Context
}

func (d *desktopDialogs) set(ctx context.Context) {
	d.mu.Lock()
	d.ctx = ctx
	d.mu.Unlock()
}

func (d *desktopDialogs) context() (context.Context, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx == nil {
		return nil, fmt.Errorf("native dialogs are not ready")
	}
	return d.ctx, nil
}

func (d *desktopDialogs) ChooseFolder(title string) (string, error) {
	ctx, err := d.context()
	if err != nil {
		return "", err
	}
	return wruntime.OpenDirectoryDialog(ctx, wruntime.OpenDialogOptions{
		Title:                title,
		CanCreateDirectories: true,
	})
}

func (d *desktopDialogs) ChooseFile(title string, filters []server.FileFilter) (string, error) {
	ctx, err := d.context()
	if err != nil {
		return "", err
	}
	opts := wruntime.OpenDialogOptions{Title: title}
	for _, f := range filters {
		opts.Filters = append(opts.Filters, wruntime.FileFilter{DisplayName: f.DisplayName, Pattern: f.Pattern})
	}
	return wruntime.OpenFileDialog(ctx, opts)
}

func main() {
	var (
		devMode    = flag.Bool("dev", false, "run the HTTP dev server instead of the desktop window")
		webDir     = flag.String("web", "", "serve the UI from this directory (development)")
		port       = flag.Int("port", 5173, "dev server port")
		screenInfo = flag.Bool("screeninfo", false, "print display metrics and exit")
		selfCheck  = flag.Bool("selfcheck", false, "print Windows/WebView2 compatibility diagnostics and exit")
	)
	flag.Parse()

	setDPIAwareness()
	if *screenInfo {
		w, h := workAreaLogical()
		fmt.Printf("workarea=%dx%d scale=%.3f\n", w, h, dpiScale())
		return
	}
	if *selfCheck {
		diag := platform.Diagnostics()
		_ = os.WriteFile(filepath.Join(os.TempDir(), "lumina-selfcheck.txt"), []byte(diag+"\n"), 0o644)
		fmt.Println(diag)
		return
	}
	if !*devMode && *webDir == "" {
		if err := platform.Check(); err != nil {
			platform.Fatal(err)
			return
		}
	}
	log.SetFlags(log.Ltime)
	paths, err := config.ResolvePaths()
	if err != nil {
		log.Fatalf("cannot resolve application paths: %v", err)
	}
	if lf, err := os.OpenFile(filepath.Join(paths.LogDir, "lumina.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if st, err := lf.Stat(); err == nil && st.Size() > 4<<20 {
			_ = lf.Truncate(0)
		}
		log.SetOutput(lf)
		defer lf.Close()
	}
	store, err := config.OpenStore(paths.ConfigDir)
	if err != nil {
		log.Fatalf("cannot open settings: %v", err)
	}
	lib, err := library.New(paths.DataFile("library.json"), paths.ArtDir)
	if err != nil {
		log.Fatalf("cannot open library: %v", err)
	}
	exe, _ := os.Executable()
	exeDir := filepath.Dir(exe)

	ff := ffmpeg.NewFFmpeg()
	st := store.Get()
	okTools := false
	if st.FfmpegPath != "" {
		okTools = ff.Locate(st.FfmpegPath, "")
	}
	if !okTools {
		okTools = ff.LocateEmbedded(paths.ToolsDir, ffmpegTool, ffprobeTool)
	}
	if !okTools {
		okTools = ff.Locate("", exeDir)
	}
	if okTools {
		if avail, dir, ver, _ := ff.Info(); avail {
			log.Printf("ffmpeg: %s (%s) [%s]", ver, dir, "ok")
		}
	} else {
		log.Printf("ffmpeg not found - playback of non-native formats is disabled until it is installed")
	}
	mgr := media.NewManager(ff, lib, paths)
	mgr.SetCacheLimit(st.CacheLimitMB)
	mgr.SetDecoder(st.Decoder)
	go mgr.DetectHardware()
	scanner := library.NewScanner(lib, ff)

	var webFS fs.FS
	dev := *devMode || *webDir != ""
	if *webDir != "" {
		webFS = os.DirFS(*webDir)
	} else {
		sub, err := fs.Sub(webAssets, "web")
		if err != nil {
			log.Fatalf("embedded web assets: %v", err)
		}
		webFS = sub
	}

	srv := server.New(config.AppVersion, paths, store, lib, scanner, mgr, ff, webFS, dev, exeDir)
	srv.SetBGM(bgmAssets)
	dlg := &desktopDialogs{}
	srv.SetDialogs(dlg)

	ov := overlay.New()
	ov.SetEnabled(st.OverlayControls)
	ov.SetOpacity(st.OverlayOpacity)
	srv.SetOverlay(ov)
	ov.SetOnAction(func(action string) {
		if action == "close" {
			_ = store.Update(func(s *config.Settings) { s.OverlayControls = false })
			ov.SetEnabled(false)
			srv.Broker.Publish("settings", store.Get())
			return
		}
		srv.Broker.Publish("overlay", map[string]any{"action": action})
	})
	if err := ov.Start(); err != nil {
		log.Printf("floating controls unavailable: %v", err)
	}

	handler := srv.Handler()

	if !dev {
		// wails:// buffers every response, so large media is served from a tiny
		// loopback HTTP server. A random token keeps other websites out.
		if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
			tokBytes := make([]byte, 16)
			_, _ = rand.Read(tokBytes)
			token := hex.EncodeToString(tokBytes)
			port := ln.Addr().(*net.TCPAddr).Port
			srv.SetMediaBase(fmt.Sprintf("http://127.0.0.1:%d", port), token)
			go func() {
				_ = http.Serve(ln, srv.MediaHandler())
			}()
			log.Printf("media server listening on 127.0.0.1:%d", port)
		} else {
			log.Printf("media server unavailable: %v", err)
		}
	}

	// Files passed on the command line ("open with") are queued for playback.
	var pending []string
	for _, a := range flag.Args() {
		if info, err := os.Stat(a); err == nil && !info.IsDir() {
			pending = append(pending, a)
		}
	}

	if *devMode {
		addr := fmt.Sprintf("127.0.0.1:%d", *port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			log.Fatalf("listen %s: %v", addr, err)
		}
		log.Printf("Lumina dev server on http://%s/  (open this URL in a browser)", addr)
		httpSrv := &http.Server{Handler: handler, ReadHeaderTimeout: 15 * time.Second}
		if err := httpSrv.Serve(ln); err != nil {
			log.Fatal(err)
		}
		return
	}

	winW, winH := 1280, 820
	if st.WindowState.Width >= 960 && st.WindowState.Height >= 620 {
		winW, winH = st.WindowState.Width, st.WindowState.Height
	}
	if aw, ah := workAreaLogical(); aw > 0 && ah > 0 {
		maxW, maxH := aw-24, ah-24
		if maxW < 560 {
			maxW = 560
		}
		if maxH < 400 {
			maxH = 400
		}
		if winW > maxW {
			winW = maxW
		}
		if winH > maxH {
			winH = maxH
		}
	}
	if winW < 600 {
		winW = 600
	}
	if winH < 420 {
		winH = 420
	}
	startState := options.Normal
	if st.WindowState.Maximised {
		startState = options.Maximised
	}
	var appCtx context.Context
	var appCtxMu sync.Mutex
	quitRequested := &atomic.Bool{}
	var showOnce sync.Once
	getAppCtx := func() context.Context {
		appCtxMu.Lock()
		defer appCtxMu.Unlock()
		return appCtx
	}
	// showWindow reveals the window once the UI has painted, so the user never
	// sees the WebView2 surface appear, resize or jump into place.
	showWindow := func() {
		showOnce.Do(func() {
			ov.SetSuspended(true)
			if ctx := getAppCtx(); ctx != nil {
				wruntime.WindowShow(ctx)
			}
		})
	}

	appOptions := &options.App{
		Title:            "Lumina",
		Width:            winW,
		Height:           winH,
		MinWidth:         520,
		MinHeight:        380,
		StartHidden:      true,
		WindowStartState: startState,
		Frameless:        true,
		BackgroundColour: &options.RGBA{R: 14, G: 14, B: 16, A: 255},
		AssetServer: &assetserver.Options{
			Handler: handler,
		},
		EnableDefaultContextMenu: false,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "6f1f8e2a-3c44-4b7e-9d21-7a5c9d0b1e42",
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				for _, a := range data.Args {
					if info, err := os.Stat(a); err == nil && !info.IsDir() {
						srv.OpenPath(a)
					}
				}
				if ctx := getAppCtx(); ctx != nil {
					ov.SetSuspended(true)
					wruntime.WindowUnminimise(ctx)
					wruntime.WindowShow(ctx)
				}
			},
		},
		Windows: &windows.Options{
			Theme:                windows.Dark,
			BackdropType:         windows.None,
			WebviewUserDataPath:  filepath.Join(paths.CacheDir, "webview"),
			ResizeDebounceMS:     40,
			IsZoomControlEnabled: false,
			// Keep WebView2 pinch handling enabled so laptop touchpad pinch
			// gestures reach the page as ctrl+wheel; page-level zoom is blocked
			// in JS and only the photo viewer consumes the gesture.
			DisablePinchZoom:                  false,
			WebviewGpuIsDisabled:              false,
			EnableSwipeGestures:               false,
			DisableWindowIcon:                 false,
			DisableFramelessWindowDecorations: false,
		},
		OnStartup: func(ctx context.Context) {
			appCtxMu.Lock()
			appCtx = ctx
			appCtxMu.Unlock()
			dlg.set(ctx)
			// Safety net: never leave the window hidden if the UI fails to load.
			time.AfterFunc(3*time.Second, showWindow)
			if st.WindowState.Maximised {
				wruntime.WindowMaximise(ctx)
			} else if st.WindowState.X != 0 || st.WindowState.Y != 0 {
				wruntime.WindowSetPosition(ctx, st.WindowState.X, st.WindowState.Y)
			} else {
				wruntime.WindowCenter(ctx)
			}
		},
		OnDomReady: func(ctx context.Context) {
			go func() {
				// Give the frontend a moment to connect its event stream.
				time.Sleep(700 * time.Millisecond)
				for _, p := range pending {
					srv.OpenPath(p)
				}
			}()
		},
		OnBeforeClose: func(ctx context.Context) bool {
			x, y := wruntime.WindowGetPosition(ctx)
			w, h := wruntime.WindowGetSize(ctx)
			max := wruntime.WindowIsMaximised(ctx)
			_ = store.Update(func(s *config.Settings) {
				s.WindowState = config.WindowState{X: x, Y: y, Width: w, Height: h, Maximised: max}
			})
			if store.Get().MinimizeToTray && !quitRequested.Load() {
				ov.SetSuspended(false)
				wruntime.WindowHide(ctx)
				return true
			}
			return false
		},
	}

	srv.SetOnReady(showWindow)
	srv.SetWindowHider(func() {
		ov.SetSuspended(false)
		if ctx := getAppCtx(); ctx != nil {
			wruntime.WindowHide(ctx)
		}
	})
	srv.SetFullscreen(func(on bool) {
		ctx := getAppCtx()
		if ctx == nil {
			return
		}
		if on {
			// Never enter fullscreen from a hidden or minimised window.
			wruntime.WindowUnminimise(ctx)
			wruntime.WindowShow(ctx)
			// Cover the taskbar and every other top-level window.
			wruntime.WindowSetAlwaysOnTop(ctx, true)
			wruntime.WindowFullscreen(ctx)
		} else {
			wruntime.WindowUnfullscreen(ctx)
			wruntime.WindowSetAlwaysOnTop(ctx, false)
		}
	})

	// The floating panel exists only while the main window is minimised/hidden.
	// Polling also catches native minimise and taskbar restore.
	go func() {
		pid := uint32(os.Getpid())
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			if getAppCtx() == nil {
				continue
			}
			ov.SetSuspended(!winstate.MainWindowHidden(pid))
		}
	}()

	// Tray icon: keeps playback alive in the notification area.
	toggleOverlay := func() bool {
		var now bool
		_ = store.Update(func(s *config.Settings) {
			s.OverlayControls = !s.OverlayControls
			now = s.OverlayControls
		})
		ov.SetEnabled(now)
		srv.Broker.Publish("settings", store.Get())
		return now
	}
	showMain := func() {
		ov.SetSuspended(true)
		if ctx := getAppCtx(); ctx != nil {
			wruntime.WindowUnminimise(ctx)
			wruntime.WindowShow(ctx)
		}
	}
	tr := tray.New(tray.Callbacks{
		Show: showMain,
		Quit: func() {
			quitRequested.Store(true)
			if ctx := getAppCtx(); ctx != nil {
				wruntime.Quit(ctx)
			}
		},
		ToggleOverlay:  toggleOverlay,
		OverlayEnabled: func() bool { return store.Get().OverlayControls },
		Action: func(a string) {
			srv.Broker.Publish("overlay", map[string]any{"action": a})
			showMain()
		},
	}, trayLabels(store.Get().Language))
	if err := tr.Start(); err != nil {
		log.Printf("tray icon unavailable: %v", err)
	}

	// Low-priority background import: periodically rescans library folders so
	// new media shows up on its own without loading the machine.
	go func() {
		last := time.Time{} // run one scan shortly after startup
		time.Sleep(20 * time.Second)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			s := store.Get()
			if !s.BackgroundScan || scanner.Running() || len(lib.Folders()) == 0 {
				continue
			}
			if time.Since(last) < time.Duration(s.ScanIntervalMin)*time.Minute {
				continue
			}
			if !ff.Available() {
				continue
			}
			last = time.Now()
			scanner.StartBackground()
		}
	}()

	if err := wails.Run(appOptions); err != nil {
		log.Fatalf("wails: %v", err)
	}
	tr.Stop()
}

// trayLabels localises the notification-area menu for the two main languages.
func trayLabels(lang string) tray.Labels {
	if strings.HasPrefix(lang, "zh") {
		return tray.Labels{
			Tooltip:   "Lumina",
			Show:      "显示主窗口",
			PlayPause: "播放 / 暂停",
			Next:      "下一首",
			Previous:  "上一首",
			Overlay:   "悬浮播放控件",
			Quit:      "退出 Lumina",
		}
	}
	return tray.Labels{
		Tooltip:   "Lumina",
		Show:      "Show Lumina",
		PlayPause: "Play / Pause",
		Next:      "Next",
		Previous:  "Previous",
		Overlay:   "Floating controls",
		Quit:      "Quit Lumina",
	}
}
