package main

import (
	"time"

	"github.com/godbus/dbus/v5"
)

// A desktop without a StatusNotifier watcher cannot offer a way back.
func trayAvailable() bool {
	result := make(chan bool, 1)
	go func() {
		bus, err := dbus.SessionBus()
		if err != nil {
			result <- false
			return
		}
		var owned bool
		err = bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&owned)
		result <- err == nil && owned
	}()
	select {
	case available := <-result:
		return available
	case <-time.After(time.Second):
		return false
	}
}
