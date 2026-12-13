package main

import (
	"syscall"
	"unsafe"
)

type processMemoryCounters struct {
	size                       uint32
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

func peakMemory() uint64 {
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	counters := processMemoryCounters{}
	counters.size = uint32(unsafe.Sizeof(counters))
	call := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	result, _, _ := call.Call(uintptr(process), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	if result == 0 {
		return 0
	}
	return uint64(counters.peakWorkingSetSize)
}
