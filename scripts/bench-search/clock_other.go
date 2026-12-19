//go:build !windows

package main

import "time"

func now() time.Time              { return time.Now() }
func elapsed(t time.Time) float64 { return float64(time.Since(t)) / float64(time.Millisecond) }
