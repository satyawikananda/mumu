//go:build windows

package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type systemSampler struct {
	lastCPU time.Duration
	lastAt  time.Time
}

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

var getProcessMemoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

func (s *systemSampler) sample() (systemSample, error) {
	process, err := windows.GetCurrentProcess()
	if err != nil {
		return systemSample{}, err
	}

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &creation, &exit, &kernel, &user); err != nil {
		return systemSample{}, err
	}
	cpu := time.Duration(kernel.Nanoseconds() + user.Nanoseconds())
	now := time.Now()
	var percent float64
	if !s.lastAt.IsZero() {
		elapsed := now.Sub(s.lastAt)
		if elapsed > 0 {
			percent = float64(cpu-s.lastCPU) / float64(elapsed) * 100
		}
	}
	s.lastCPU, s.lastAt = cpu, now

	counters := processMemoryCounters{cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	if _, _, err := getProcessMemoryInfo.Call(
		uintptr(process),
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.cb),
	); err != nil {
		return systemSample{}, err
	}

	return systemSample{CPUPercent: percent, MaxRSSBytes: uint64(counters.peakWorkingSetSize)}, nil
}
