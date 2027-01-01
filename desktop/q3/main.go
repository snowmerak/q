// Command q3-desktop hosts Q3 in a Wails 3 window.
package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/snowmerak/q/v3/internal/q3ui"
	cdp "github.com/snowmerak/q/v3/pkg/cdp/cli"
	q3web "github.com/snowmerak/q/v3/web/q3"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	ctx := context.Background()
	if len(os.Args) > 1 && os.Args[1] == "cdp" {
		os.Exit(cdp.MainWithOptions(ctx, os.Args[2:], os.Stdin, os.Stdout, os.Stderr, cdp.Options{CommandPrefix: []string{"cdp"}}))
	}
	startHidden := flag.Bool("start-hidden", false, "start Q3 in the system tray")
	flag.BoolVar(startHidden, "background", false, "alias for --start-hidden")
	noTray := flag.Bool("no-tray", false, "quit on close and disable the tray")
	flag.Parse()
	dir, err := q3ui.DataDirectory("")
	var server *q3ui.Server
	var window *application.WebviewWindow
	var quitting atomic.Bool
	show := func() {
		application.InvokeAsync(func() {
			if quitting.Load() || window == nil {
				return
			}
			server.Foreground()
			window.Show()
			// A Windows launcher can force SW_HIDE on the first ShowWindow call.
			if runtime.GOOS == "windows" && !window.IsVisible() {
				window.Show()
			}
			if window.IsMinimised() {
				window.UnMinimise()
			}
			window.Focus()
		})
	}
	trayEnabled := !*noTray && trayAvailable()
	hidden := *startHidden && trayEnabled
	opts := application.Options{
		Name: "Q3", Icon: q3web.Icon, Description: "Q3 개인 에이전트",
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown: func() { quitting.Store(true) },
	}
	if err == nil {
		opts.SingleInstance = &application.SingleInstanceOptions{
			UniqueID:       profileID(dir),
			AdditionalData: map[string]string{"hidden": strconv.FormatBool(hidden)},
			OnSecondInstanceLaunch: func(second application.SecondInstanceData) {
				if second.AdditionalData["hidden"] != "true" {
					show()
				}
			},
		}
	}
	app := application.New(opts)
	if err == nil {
		server, err = q3ui.Open(ctx, dir, func(directory bool) (string, error) {
			return app.Dialog.OpenFile().CanChooseDirectories(directory).CanChooseFiles(!directory).PromptForSingleSelection()
		})
	}
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			app.Dialog.Error().SetTitle("Q3").SetMessage(err.Error()).Show()
			app.Quit()
		})
	} else {
		defer server.Close()
		if trayEnabled {
			server.EnableTray(hidden)
		}
		window = app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Q3", Width: 1260, Height: 830, MinWidth: 540, MinHeight: 520, URL: server.URL(), Hidden: hidden})
		if trayEnabled {
			tray := app.SystemTray.New()
			tray.SetIcon(q3web.Icon)
			tray.SetTooltip("Q3 · 클릭하여 열기")
			tray.OnClick(show)
			menu := app.NewMenu()
			menu.Add("Q3 열기").OnClick(func(*application.Context) { show() })
			menu.AddSeparator()
			menu.Add("Q3 종료").OnClick(func(*application.Context) {
				quitting.Store(true)
				app.Quit()
			})
			tray.SetMenu(menu)
			window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
				if !quitting.Load() && server.HideToTray() {
					e.Cancel()
					window.Hide()
				}
			})
			if runtime.GOOS == "darwin" {
				app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { show() })
			}
		}
	}
	if runErr := app.Run(); runErr != nil {
		_, _ = fmt.Fprintln(os.Stderr, runErr)
	}
}

// Single-instance notifications must not switch between independent profiles.
func profileID(dir string) string {
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	sum := sha256.Sum256([]byte(dir))
	return fmt.Sprintf("io.github.snowmerak.q3.desktop.r%x", sum[:12])
}
