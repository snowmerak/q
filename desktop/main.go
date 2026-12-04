// Command q-desktop runs the Wails v3 desktop shell around Q v2's in-process
// application core (pkg/app), providing a native WebView window and system tray.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	cdpcli "github.com/snowmerak/q/v2/pkg/cdp/cli"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "cdp" {
		return cdpcli.MainWithOptions(context.Background(), args[1:], os.Stdin, os.Stdout, os.Stderr, cdpcli.Options{
			CommandPrefix: []string{"cdp"},
		})
	}

	fs := flag.NewFlagSet("q-desktop", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "global q data directory override (default ~/.q or $Q_DATA_DIR)")
	workSession := fs.String("work-session", "", "run an existing work session at launch")
	listen := fs.String("listen", "", "HTTP listen address override for the launch session")
	startHidden := fs.Bool("start-hidden", false, "run the launch session minimized to the system tray")
	noTray := fs.Bool("no-tray", false, "disable the tray and quit when the work-session window closes")
	registerAutostart := fs.Bool("register-autostart", false, "register launch-at-login and exit")
	unregisterAutostart := fs.Bool("unregister-autostart", false, "unregister launch-at-login and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if *registerAutostart || *unregisterAutostart {
		wailsApp := application.New(application.Options{Name: "Q", Description: "Character-chat-first AI platform"})
		if _, err := toggleAutostart(wailsApp.Autostart, *registerAutostart && !*unregisterAutostart); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "q-desktop: autostart configuration failed: %v\n", err)
			return 1
		}
		return 0
	}

	root, err := config.ResolveDataDir(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "q-desktop: %v\n", err)
		return 1
	}
	launchID := config.DefaultWorkSession
	if *workSession != "" {
		launchID = *workSession
		if _, err := config.WorkSessionDir(root, launchID); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "q-desktop: open work session %q: %v\n", launchID, err)
			return 1
		}
	}
	rootCtx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	sessions := newDesktopSessions(rootCtx, root)
	defer sessions.close()

	var quitting atomic.Bool
	var launcher *application.WebviewWindow
	var wailsApp *application.App
	var tray *application.SystemTray
	var autoItem *application.MenuItem
	var browserItem *application.MenuItem

	showLauncher := func() {
		application.InvokeAsync(func() {
			if !quitting.Load() && launcher != nil {
				focusWindow(launcher)
			}
		})
	}
	windows := make(map[*sessionRun]*application.WebviewWindow)
	openWindow := func(id string, run *sessionRun) {
		application.InvokeAsync(func() {
			if quitting.Load() || sessions.running(id) != run {
				return
			}
			win := windows[run]
			if win == nil {
				title := "Q — " + id
				if id == config.DefaultWorkSession {
					title = "Q — Default"
				}
				win = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
					Title: title, Width: 1280, Height: 820, MinWidth: 960, MinHeight: 640, URL: run.url,
				})
				win.RegisterHook(events.Common.WindowClosing, func(ev *application.WindowEvent) {
					if !quitting.Load() && sessions.running(id) == run {
						win.Hide()
						ev.Cancel()
					}
				})
				windows[run] = win
			}
			focusWindow(win)
		})
	}
	sessions.onExit = func(id string, run *sessionRun) {
		if quitting.Load() {
			return
		}
		application.InvokeAsync(func() {
			if quitting.Load() {
				return
			}
			if win := windows[run]; win != nil {
				delete(windows, run)
				win.Close()
			}
			if id == config.DefaultWorkSession && sessions.running(id) == nil && autoItem != nil {
				autoItem.SetEnabled(false)
				browserItem.SetEnabled(false)
				tray.SetTooltip("Q Work Sessions")
			}
		})
	}

	// Each data root has one launcher, including while every window is hidden in the tray.
	lockRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		lockRoot = root
	}
	if runtime.GOOS == "windows" {
		lockRoot = strings.ToLower(lockRoot)
	}
	rootHash := sha256.Sum256([]byte(lockRoot))
	wailsApp = application.New(application.Options{
		Name: "Q", Description: "Character-chat-first AI platform", Icon: appIconBytes(),
		Assets: application.AssetOptions{Handler: launcherHandler(sessions, openWindow), DisableLogging: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: fmt.Sprintf("io.github.snowmerak.q.desktop.r%x", rootHash[:12]),
			OnSecondInstanceLaunch: func(instance application.SecondInstanceData) {
				if instance.AdditionalData["hidden"] != "true" {
					showLauncher()
				}
			},
			AdditionalData: map[string]string{"hidden": strconv.FormatBool(*startHidden)},
		},
		DisableDefaultSignalHandler: true,
		OnShutdown: func() {
			quitting.Store(true)
			cancel()
			sessions.close()
		},
	})

	launcher = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "work-sessions", Title: "Q Work Sessions", Width: 740, Height: 620, MinWidth: 460, MinHeight: 410,
		Hidden: *startHidden && !*noTray,
	})
	launcher.RegisterHook(events.Common.WindowClosing, func(ev *application.WindowEvent) {
		if shouldHideOnClose(*noTray, quitting.Load()) {
			launcher.Hide()
			ev.Cancel()
		} else if !quitting.Load() {
			ev.Cancel()
			wailsApp.Quit()
		}
	})

	sessions.configureDefault = func(instance *app.App) {
		syncer := newDesktopAutostartSync(wailsApp.Autostart, func(enabled bool, autostartErr string) {
			instance.SetDesktopStatus(app.DesktopStatus{Managed: true, StartAtLogin: enabled, AutostartError: autostartErr})
			if autoItem == nil || quitting.Load() {
				return
			}
			application.InvokeAsync(func() {
				if quitting.Load() {
					return
				}
				status := instance.DesktopStatus()
				autoItem.SetEnabled(true)
				autoItem.SetChecked(status.StartAtLogin)
				browserItem.SetEnabled(true)
				tray.SetTooltip(formatTrayTooltip(formatLoopbackURL(instance.Addr()), instance.MobileWebStatus()))
			})
		})
		initial := instance.CurrentConfig()
		syncer.SyncFromConfig(initial, initial, true)
		instance.SetConfigChangeHook(func(prev, next config.Config) {
			syncer.SyncFromConfig(prev, next, false)
		})
	}

	if !*noTray {
		tray = wailsApp.SystemTray.New()
		tray.SetIcon(appIconBytes())
		tray.SetTooltip("Q Work Sessions")
		tray.OnClick(showLauncher)

		menu := wailsApp.NewMenu()
		menu.Add("Work Sessions").OnClick(func(*application.Context) { showLauncher() })
		browserItem = menu.Add("Open Default Session in Browser").SetEnabled(false)
		browserItem.OnClick(func(*application.Context) {
			if run := sessions.running(config.DefaultWorkSession); run != nil {
				_ = wailsApp.Browser.OpenURL(run.url)
			}
		})
		autostartEnabled, _ := wailsApp.Autostart.IsEnabled()
		autoItem = menu.AddCheckbox("Start Default Session at Login", autostartEnabled).SetEnabled(false)
		autoItem.OnClick(func(*application.Context) {
			want := autoItem.Checked()
			go func() {
				if err := sessions.setDefaultStartAtLogin(want); err != nil {
					_, _ = fmt.Fprintf(os.Stderr, "q-desktop: persist start_at_login: %v\n", err)
				}
			}()
		})
		menu.AddSeparator()
		menu.Add("Quit Q").OnClick(func(*application.Context) { wailsApp.Quit() })
		tray.SetMenu(menu)
	}

	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if *startHidden || *workSession != "" || *listen != "" {
			go func() {
				if err := sessions.start(launchID, *listen); err != nil {
					_, _ = fmt.Fprintf(os.Stderr, "q-desktop: start work session %q: %v\n", launchID, err)
					return
				}
				if run := sessions.running(launchID); run != nil && !*startHidden {
					openWindow(launchID, run)
				}
			}()
		}
		go func() {
			<-rootCtx.Done()
			if !quitting.Load() {
				wailsApp.Quit()
			}
		}()
	})

	if err := wailsApp.Run(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "q-desktop: GUI error: %v\n", err)
		return 1
	}
	return 0
}

func focusWindow(window *application.WebviewWindow) {
	window.Show()
	window.Restore()
	window.Focus()
}

type autostartController interface {
	IsEnabled() (bool, error)
	EnableWithOptions(application.AutostartOptions) error
	Disable() error
}

type desktopAutostartSync struct {
	mu       sync.Mutex
	mgr      autostartController
	onUpdate func(enabled bool, autostartErr string)
}

func newDesktopAutostartSync(mgr autostartController, onUpdate func(enabled bool, autostartErr string)) *desktopAutostartSync {
	return &desktopAutostartSync{mgr: mgr, onUpdate: onUpdate}
}

func (s *desktopAutostartSync) SyncFromConfig(prev, next config.Config, initial bool) (bool, error) {
	var desired, shouldApply bool
	switch {
	case next.Server.StartAtLogin != nil:
		desired = *next.Server.StartAtLogin
		shouldApply = true
	case initial:
		if next.Server.MobileWeb.Enabled {
			desired = true
			shouldApply = true
		}
	default:
		if prev.Server.MobileWeb.Enabled != next.Server.MobileWeb.Enabled || prev.Server.StartAtLogin != nil {
			desired = next.Server.MobileWeb.Enabled
			shouldApply = true
		}
	}

	s.mu.Lock()
	var actual bool
	var outErr error
	if s.mgr == nil {
		outErr = errors.New("autostart manager is nil")
	} else {
		cur, isErr := s.mgr.IsEnabled()
		actual = cur
		if !shouldApply {
			outErr = isErr
		} else if isErr == nil && cur == desired {
			actual = cur
		} else {
			actual, outErr = toggleAutostart(s.mgr, desired)
			if outErr != nil && isErr == nil {
				actual = cur
			}
		}
	}
	cb := s.onUpdate
	errMsg := ""
	if outErr != nil {
		errMsg = outErr.Error()
	}
	if cb != nil {
		cb(actual, errMsg)
	}
	s.mu.Unlock()
	return actual, outErr
}

func formatTrayTooltip(baseURL string, mw app.MobileWebStatus) string {
	if mw.Running {
		if len(mw.URLs) > 0 {
			return fmt.Sprintf("Q (%s · Mobile: %s)", baseURL, mw.URLs[0])
		}
		if mw.BoundAddress != "" {
			return fmt.Sprintf("Q (%s · Mobile: http://%s)", baseURL, mw.BoundAddress)
		}
	}
	if mw.Enabled && mw.Error != "" {
		return fmt.Sprintf("Q (%s · Mobile bind error)", baseURL)
	}
	return "Q (" + baseURL + ")"
}

func toggleAutostart(mgr autostartController, want bool) (bool, error) {
	if mgr == nil {
		return false, errors.New("autostart manager is nil")
	}
	if want {
		if err := mgr.EnableWithOptions(application.AutostartOptions{
			Arguments: []string{"--start-hidden"},
		}); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := mgr.Disable(); err != nil {
		return true, err
	}
	return false, nil
}

func formatLoopbackURL(addr string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "http://" + strings.TrimSpace(addr)
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func shouldHideOnClose(noTray, quitting bool) bool {
	return !noTray && !quitting
}
