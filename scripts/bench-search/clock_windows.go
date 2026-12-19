package main

import (
	"syscall"
	"unsafe"
)

// The default Go clock on Windows ARM64 can return identical ticks for
// sub-millisecond index queries. Use the high resolution counter instead.
var kernel = syscall.NewLazyDLL("kernel32.dll")
var counter = kernel.NewProc("QueryPerformanceCounter")
var frequency = read(kernel.NewProc("QueryPerformanceFrequency"))

func read(proc *syscall.LazyProc) int64 {
	var v int64
	if ok, _, err := proc.Call(uintptr(unsafe.Pointer(&v))); ok == 0 {
		panic(err)
	}
	return v
}

func now() int64              { return read(counter) }
func elapsed(t int64) float64 { return float64(now()-t) * 1000 / float64(frequency) }
