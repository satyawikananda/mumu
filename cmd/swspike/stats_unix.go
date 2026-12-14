//go:build unix

package main

import (
	"runtime"
	"syscall"
	"time"
)

type systemSampler struct {
	lastCPU time.Duration
	lastAt  time.Time
}

func (s *systemSampler) sample() (systemSample, error) {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return systemSample{}, err
	}

	cpu := timeval(usage.Utime) + timeval(usage.Stime)
	now := time.Now()
	var percent float64
	if !s.lastAt.IsZero() {
		elapsed := now.Sub(s.lastAt)
		if elapsed > 0 {
			percent = float64(cpu-s.lastCPU) / float64(elapsed) * 100
		}
	}
	s.lastCPU, s.lastAt = cpu, now

	rss := uint64(usage.Maxrss)
	if runtime.GOOS == "linux" {
		rss *= 1024 // Linux reports KiB; macOS reports bytes.
	}

	return systemSample{CPUPercent: percent, MaxRSSBytes: rss}, nil
}

func timeval(value syscall.Timeval) time.Duration {
	return time.Duration(value.Sec)*time.Second + time.Duration(value.Usec)*time.Microsecond
}
