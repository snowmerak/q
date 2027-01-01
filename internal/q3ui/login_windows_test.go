package q3ui

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/q3"
	"golang.org/x/sys/windows/registry"
)

func testLogin(t *testing.T) windowsLogin {
	t.Helper()
	l := windowsLogin{`Software\Q3-Test-` + uuid.NewString(), `"C:\Q3 Test\q3-desktop.exe" --start-hidden`}
	t.Cleanup(func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, l.key); err != nil && !errors.Is(err, registry.ErrNotExist) {
			t.Error(err)
		}
	})
	return l
}

func TestLoginSettings(t *testing.T) {
	s := fixture(t, nil)
	var err error
	s.cfg, err = q3.LoadConfig(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	v := s.settings()
	if v.StartAtLogin != nil {
		t.Fatal("browser exposed desktop startup")
	}
	on := true
	v.SetStartAtLogin = &on
	if _, err := s.saveSettings(&v); err == nil {
		t.Fatal("browser changed desktop startup")
	}
	login := testLogin(t)
	s.desktop = desktopState{tray: true, login: login}
	v = s.settings()
	if v.StartAtLogin == nil || *v.StartAtLogin {
		t.Fatal("startup should default to off", v.LoginError)
	}
	for _, enable := range []bool{true, false} {
		v.SetStartAtLogin = &enable
		v.Search.QuitOnClose = true
		v = run(t, s, request{Action: "configure", Settings: &v}).(settings)
		if v.StartAtLogin == nil || *v.StartAtLogin != enable || v.SetStartAtLogin != nil || !v.Search.QuitOnClose {
			t.Fatal("unexpected startup or close policy", v.LoginError)
		}
		want := ""
		if enable {
			want = login.command
		}
		if got, err := login.read(); err != nil || got != want {
			t.Fatalf("Run value %q, want %q, err %v", got, want, err)
		}
	}
}

func TestLoginRegistrationOwnership(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || newLoginStartup().(windowsLogin).command != `"`+exe+`" --start-hidden` {
		t.Fatal("expected quoted desktop executable with --start-hidden", err)
	}
	l := testLogin(t)
	const other = `"D:\Q3\q3-desktop.exe" --start-hidden`
	if err := l.write(other); err != nil {
		t.Fatal(err)
	}
	if undo, err := l.set(false); err != nil || undo != nil {
		t.Fatal("disabled another installation", err)
	}
	undo, err := l.set(true)
	if err != nil || undo == nil {
		t.Fatal("could not enable startup", err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if got, err := l.read(); err != nil || got != other {
		t.Fatal("failed to restore previous setting", got, err)
	}
}
