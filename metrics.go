package main

import (
	"fmt"
	"runtime"
	"sort"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// ProcessInfo holds info about a single process
type ProcessInfo struct {
	PID        int32
	Name       string
	CPUPercent float64
	MemPercent float32
	RSS        uint64
}

// SystemMetrics holds all collected metrics
type SystemMetrics struct {
	Timestamp    time.Time
	CPUPercent   float64
	CPUCount     int
	PerCPU       []float64
	MemTotal     uint64
	MemUsed      uint64
	MemPercent   float64
	Load1        float64
	Load5        float64
	Load15       float64
	NetSent      uint64
	NetRecv      uint64
	NetSentSpeed uint64 // bytes per second
	NetRecvSpeed uint64 // bytes per second
	Processes    []ProcessInfo
	GoRoutines   int
	GoVersion    string
	GCNum        uint32
	GoAlloc      uint64
	GoSys        uint64
	Uptime       uint64
	Hostname     string
}

var (
	prevNetIO     *net.IOCountersStat
	prevNetIOTime time.Time
)

// Collect gathers all system metrics
func Collect() (*SystemMetrics, error) {
	m := &SystemMetrics{Timestamp: time.Now()}

	// CPU
	percent, err := cpu.Percent(0, true)
	if err == nil && len(percent) > 0 {
		var total float64
		for _, p := range percent {
			total += p
		}
		m.CPUPercent = total / float64(len(percent))
		m.PerCPU = percent
		m.CPUCount = len(percent)
	}

	// Memory
	vmStat, err := mem.VirtualMemory()
	if err == nil {
		m.MemTotal = vmStat.Total
		m.MemUsed = vmStat.Used
		m.MemPercent = vmStat.UsedPercent
	}

	// Load Average
	loadStat, err := load.Avg()
	if err == nil && loadStat != nil {
		m.Load1 = loadStat.Load1
		m.Load5 = loadStat.Load5
		m.Load15 = loadStat.Load15
	}

	// Network
	netIO, err := net.IOCounters(false)
	if err == nil && len(netIO) > 0 {
		io := netIO[0]
		m.NetSent = io.BytesSent
		m.NetRecv = io.BytesRecv

		if prevNetIO != nil {
			duration := time.Since(prevNetIOTime).Seconds()
			if duration > 0 {
				m.NetSentSpeed = uint64(float64(io.BytesSent-prevNetIO.BytesSent) / duration)
				m.NetRecvSpeed = uint64(float64(io.BytesRecv-prevNetIO.BytesRecv) / duration)
			}
		}
		prevNetIO = &io
		prevNetIOTime = time.Now()
	}

	// Processes
	procs, err := process.Processes()
	if err == nil {
		var procInfos []ProcessInfo
		for _, p := range procs {
			name, _ := p.Name()
			cpuP, _ := p.CPUPercent()
			memP, _ := p.MemoryPercent()
			memInfo, _ := p.MemoryInfo()
			var rss uint64
			if memInfo != nil {
				rss = memInfo.RSS
			}
			if cpuP > 0 || memP > 0 {
				procInfos = append(procInfos, ProcessInfo{
					PID:        p.Pid,
					Name:       name,
					CPUPercent: cpuP,
					MemPercent: memP,
					RSS:        rss,
				})
			}
		}
		// Sort by CPU desc
		sort.Slice(procInfos, func(i, j int) bool {
			return procInfos[i].CPUPercent > procInfos[j].CPUPercent
		})
		if len(procInfos) > 10 {
			procInfos = procInfos[:10]
		}
		m.Processes = procInfos
	}

	// Runtime info
	m.GoRoutines = runtime.NumGoroutine()
	m.GoVersion = runtime.Version()

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	m.GCNum = memStats.NumGC
	m.GoAlloc = memStats.Alloc
	m.GoSys = memStats.Sys

	// Host info
	hostInfo, err := host.Info()
	if err == nil {
		m.Uptime = hostInfo.Uptime
		m.Hostname = hostInfo.Hostname
	}

	return m, nil
}

func formatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func formatSeconds(s uint64) string {
	d := time.Duration(s) * time.Second
	if d < time.Minute {
		return fmt.Sprintf("%ds", s)
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	days := int(d.Hours()) / 24
	return fmt.Sprintf("%dd%dh", days, int(d.Hours())%24)
}
