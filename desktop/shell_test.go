package main

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestFormatLoopbackURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:17070": "http://127.0.0.1:17070",
		"0.0.0.0:17070":   "http://127.0.0.1:17070",
		"[::]:17070":      "http://127.0.0.1:17070",
		":17070":          "http://127.0.0.1:17070",
	}
	for in, want := range cases {
		if got := formatLoopbackURL(in); got != want {
			t.Fatalf("formatLoopbackURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppIconBytesValidPNG(t *testing.T) {
	raw := appIconBytes()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Fatalf("icon dimensions = %dx%d, want 64x64", b.Dx(), b.Dy())
	}
}

func TestShouldHideOnClose(t *testing.T) {
	if !shouldHideOnClose(false, false) {
		t.Fatal("expected hide when tray enabled and not quitting")
	}
	if shouldHideOnClose(true, false) {
		t.Fatal("expected quit when no-tray enabled")
	}
	if shouldHideOnClose(false, true) {
		t.Fatal("expected quit when quitting=true")
	}
}

type fakeAutostart struct {
	enabled  bool
	lastOpts application.AutostartOptions
	err      error
}

func (f *fakeAutostart) IsEnabled() (bool, error) { return f.enabled, f.err }
func (f *fakeAutostart) EnableWithOptions(opts application.AutostartOptions) error {
	f.lastOpts = opts
	if f.err != nil {
		return f.err
	}
	f.enabled = true
	return nil
}
func (f *fakeAutostart) Disable() error {
	if f.err != nil {
		return f.err
	}
	f.enabled = false
	return nil
}

func TestToggleAutostart(t *testing.T) {
	mgr := &fakeAutostart{}
	state, err := toggleAutostart(mgr, true)
	if err != nil || !state || !mgr.enabled {
		t.Fatalf("enable failed: state=%v enabled=%v err=%v", state, mgr.enabled, err)
	}
	if !reflect.DeepEqual(mgr.lastOpts.Arguments, []string{"--start-hidden"}) {
		t.Fatalf("unexpected autostart arguments: %+v", mgr.lastOpts.Arguments)
	}

	state, err = toggleAutostart(mgr, false)
	if err != nil || state || mgr.enabled {
		t.Fatalf("disable failed: state=%v enabled=%v err=%v", state, mgr.enabled, err)
	}

	failing := &fakeAutostart{enabled: false, err: errors.New("registry denied")}
	state, err = toggleAutostart(failing, true)
	if err == nil || state {
		t.Fatalf("expected rollback on error: state=%v err=%v", state, err)
	}
}

func TestPackagingIconsPresent(t *testing.T) {
	for _, rel := range []string{
		filepath.Join("packaging", "icon.ico"),
		filepath.Join("packaging", "icons.icns"),
	} {
		info, err := os.Stat(rel)
		if err != nil {
			t.Fatalf("stat %s: %v", rel, err)
		}
		if info.Size() == 0 {
			t.Fatalf("%s is empty", rel)
		}
	}
}

func TestDesktopAutostartSync(t *testing.T) {
	t.Run("initial mobile_web enabled enables autostart when start_at_login nil", func(t *testing.T) {
		mgr := &fakeAutostart{}
		var seenEnabled bool
		syncer := newDesktopAutostartSync(mgr, func(enabled bool, _ string) {
			seenEnabled = enabled
		})
		cfg := config.Default()
		cfg.Server.MobileWeb.Enabled = true
		got, err := syncer.SyncFromConfig(cfg, cfg, true)
		if err != nil || !got || !mgr.enabled || !seenEnabled {
			t.Fatalf("expected autostart enabled, got=%v mgr=%v seen=%v err=%v", got, mgr.enabled, seenEnabled, err)
		}
	})

	t.Run("initial mobile_web disabled preserves existing OS autostart", func(t *testing.T) {
		mgr := &fakeAutostart{enabled: true}
		var seenEnabled bool
		syncer := newDesktopAutostartSync(mgr, func(enabled bool, _ string) {
			seenEnabled = enabled
		})
		cfg := config.Default()
		got, err := syncer.SyncFromConfig(cfg, cfg, true)
		if err != nil || !got || !mgr.enabled || !seenEnabled {
			t.Fatalf("expected pre-existing autostart preserved, got=%v mgr=%v seen=%v err=%v", got, mgr.enabled, seenEnabled, err)
		}
	})

	t.Run("runtime mobile_web toggle enables then disables autostart when start_at_login nil", func(t *testing.T) {
		mgr := &fakeAutostart{}
		syncer := newDesktopAutostartSync(mgr, nil)
		prev := config.Default()
		next := config.Default()
		next.Server.MobileWeb.Enabled = true
		if got, err := syncer.SyncFromConfig(prev, next, false); err != nil || !got || !mgr.enabled {
			t.Fatalf("expected enable on mobile_web true, got=%v mgr=%v err=%v", got, mgr.enabled, err)
		}
		if got, err := syncer.SyncFromConfig(next, prev, false); err != nil || got || mgr.enabled {
			t.Fatalf("expected disable on mobile_web false, got=%v mgr=%v err=%v", got, mgr.enabled, err)
		}
	})

	t.Run("explicit start_at_login overrides mobile_web enabled", func(t *testing.T) {
		mgr := &fakeAutostart{enabled: true}
		syncer := newDesktopAutostartSync(mgr, nil)
		falseVal := false
		trueVal := true

		cfgOff := config.Default()
		cfgOff.Server.MobileWeb.Enabled = true
		cfgOff.Server.StartAtLogin = &falseVal
		if got, err := syncer.SyncFromConfig(config.Default(), cfgOff, true); err != nil || got || mgr.enabled {
			t.Fatalf("expected explicit false override to disable, got=%v mgr=%v err=%v", got, mgr.enabled, err)
		}

		cfgOn := config.Default()
		cfgOn.Server.MobileWeb.Enabled = false
		cfgOn.Server.StartAtLogin = &trueVal
		if got, err := syncer.SyncFromConfig(cfgOff, cfgOn, false); err != nil || !got || !mgr.enabled {
			t.Fatalf("expected explicit true override to enable, got=%v mgr=%v err=%v", got, mgr.enabled, err)
		}
	})
}

func TestFormatTrayTooltip(t *testing.T) {
	if got := formatTrayTooltip("http://127.0.0.1:17070", app.MobileWebStatus{}); got != "Q (http://127.0.0.1:17070)" {
		t.Fatalf("unexpected stopped tooltip: %q", got)
	}
	if got := formatTrayTooltip("http://127.0.0.1:17070", app.MobileWebStatus{
		Enabled: true, Running: true, URLs: []string{"http://192.168.1.5:17071"},
	}); got != "Q (http://127.0.0.1:17070 · Mobile: http://192.168.1.5:17071)" {
		t.Fatalf("unexpected running tooltip: %q", got)
	}
}
