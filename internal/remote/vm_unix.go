//go:build !windows

package remote

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

func (a *Agent) executeVM(t Task) (bool, map[string]any) {
	switch t.Operation {
	case "vm_disk":
		mounts := a.AllowedMounts
		if len(mounts) == 0 {
			mounts = []string{"/"}
		}
		target := "/"
		if raw, ok := t.Args["mount"].(string); ok && raw != "" {
			target = raw
		}
		if !slices.Contains(mounts, target) {
			return false, map[string]any{"error": "ponto de montagem fora da lista autorizada"}
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(target, &st); err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		total := st.Blocks * uint64(st.Bsize)
		avail := st.Bavail * uint64(st.Bsize)
		used := total - avail
		var pct float64
		if total > 0 {
			pct = float64(used) * 100 / float64(total)
		}
		return true, map[string]any{
			"os":       "linux",
			"mount":    target,
			"total_mb": total / (1024 * 1024),
			"used_mb":  used / (1024 * 1024),
			"avail_mb": avail / (1024 * 1024),
			"used_pct": int(pct + 0.5),
		}
	case "vm_memory":
		raw, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		vals := parseMeminfo(string(raw))
		total, avail := vals["MemTotal"], vals["MemAvailable"]
		var pct int
		if total > 0 {
			pct = int(float64(total-avail)*100/float64(total) + 0.5)
		}
		return true, map[string]any{
			"os":       "linux",
			"total_mb": total / 1024,
			"avail_mb": avail / 1024,
			"used_pct": pct,
		}
	case "vm_load":
		raw, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		fields := strings.Fields(string(raw))
		if len(fields) < 3 {
			return false, map[string]any{"error": "loadavg invalido"}
		}
		return true, map[string]any{"os": "linux", "load1": fields[0], "load5": fields[1], "load15": fields[2]}
	default:
		return false, map[string]any{"error": "operacao nao permitida"}
	}
}

func parseMeminfo(raw string) map[string]int64 {
	out := map[string]int64{}
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
			out[key] = v
		}
	}
	return out
}
