// Command q3-desktop hosts Q3 in a Wails 3 window.
package main

import (
	"context"
	"fmt"
	"os"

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
	app := application.New(application.Options{Name: "Q3", Icon: q3web.Icon, Description: "Q3 개인 에이전트", Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true}})
	server, err := q3ui.Open(ctx, "", func(directory bool) (string, error) {
		return app.Dialog.OpenFile().CanChooseDirectories(directory).CanChooseFiles(!directory).PromptForSingleSelection()
	})
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			app.Dialog.Error().SetTitle("Q3").SetMessage(err.Error()).Show()
			app.Quit()
		})
	} else {
		defer server.Close()
		app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Q3", Width: 1260, Height: 830, MinWidth: 540, MinHeight: 520, URL: server.URL()})
	}
	if err = app.Run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
	}
}
