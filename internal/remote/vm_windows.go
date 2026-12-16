//go:build windows

package remote

import (
	"runtime"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
)

func (a *Agent) executeVM(t Task) (bool, map[string]any) {
	switch t.Operation {
	case "vm_disk":
		mounts := a.AllowedMounts
		if len(mounts) == 0 {
			mounts = []string{`C:\`}
		}
		target := mounts[0]
		if raw, ok := t.Args["mount"].(string); ok && raw != "" {
			target = raw
		}
		if !slices.Contains(mounts, target) {
			return false, map[string]any{"error": "unidade fora da lista autorizada"}
		}
		p, err := windows.UTF16PtrFromString(target)
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		var freeAvail, totalBytes, totalFree uint64
		if err := windows.GetDiskFreeSpaceEx(p, &freeAvail, &totalBytes, &totalFree); err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		used := totalBytes - freeAvail
		var pct float64
		if totalBytes > 0 {
			pct = float64(used) * 100 / float64(totalBytes)
		}
		return true, map[string]any{
			"os":       "windows",
			"mount":    target,
			"total_mb": totalBytes / (1024 * 1024),
			"used_mb":  used / (1024 * 1024),
			"avail_mb": freeAvail / (1024 * 1024),
			"used_pct": int(pct + 0.5),
		}
	case "vm_memory":
		var mem memoryStatusEx
		mem.Length = uint32(unsafe.Sizeof(mem))
		r1, _, err := procGlobalMemoryStatus.Call(uintptr(unsafe.Pointer(&mem)))
		if r1 == 0 {
			return false, map[string]any{"error": err.Error()}
		}
		return true, map[string]any{
			"os":       "windows",
			"total_mb": mem.TotalPhys / (1024 * 1024),
			"avail_mb": mem.AvailPhys / (1024 * 1024),
			"used_pct": int(mem.MemoryLoad),
		}
	case "vm_load":
		return true, map[string]any{
			"os":       "windows",
			"num_cpu":  runtime.NumCPU(),
			"platform": runtime.GOARCH,
		}
	default:
		return false, map[string]any{"error": "operacao nao permitida"}
	}
}
