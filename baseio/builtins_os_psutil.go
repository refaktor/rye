//go:build !no_os && !b_wasm && !no_psutil
// +build !no_os,!b_wasm,!no_psutil

package baseio

import (
	"fmt"
	"strings"
	"time"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/process"
)

var builtins_os_psutil = map[string]*env.Builtin{
	"process?": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Gets a native process object by PID (gopsutil process).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch pid := arg0.(type) {
			case env.Integer:
				proc, err := process.NewProcess(int32(pid.Value))
				if err != nil {
					return evaldo.MakeBuiltinError(ps, err.Error(), "process?")
				}
				return *env.NewNative(ps.Idx, proc, "process")
			default:
				return *evaldo.MakeArgError(ps, 1, []env.Type{env.IntegerType}, "process?")
			}
		},
	},

	// Args:
	// * none
	// Returns:
	// * dictionary containing information about the host system (hostname, uptime, OS, etc.)
	"host-info?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets information about the host system.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			v, err := host.Info()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "host-info?")
			}
			r := env.NewDict(make(map[string]any, 10))
			r.Data["hostname"] = *env.NewString(v.Hostname)
			r.Data["uptime"] = *env.NewInteger(int64(v.Uptime))
			r.Data["boot-time"] = *env.NewInteger(int64(v.BootTime))
			r.Data["procs"] = *env.NewInteger(int64(v.Procs))
			r.Data["os"] = *env.NewString(v.OS)
			r.Data["platform"] = *env.NewString(v.Platform)
			r.Data["platform-family"] = *env.NewString(v.PlatformFamily)
			r.Data["platform-version"] = *env.NewString(v.PlatformVersion)
			r.Data["kernel-version"] = *env.NewString(v.KernelVersion)
			r.Data["virtualization-system"] = *env.NewString(v.VirtualizationSystem)
			return *r
		},
	},
	// Args:
	// * none
	// Returns:
	// * table containing information about users (user, terminal, host, started)
	"users?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets information about users currently logged into the system.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			users, err := host.Users()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "users?")
			}
			s := env.NewTable([]string{"User", "Terminal", "Host", "Started"})
			for _, user := range users {
				vals := []any{
					*env.NewString(user.User),
					*env.NewString(user.Terminal),
					*env.NewString(user.Host),
					*env.NewInteger(int64(user.Started)),
				}
				s.AddRow(*env.NewTableRow(vals, s))
			}
			return *s
		},
	},

	// Args:
	// * none
	// Returns:
	// * dictionary with keys "1", "5", and "15" representing load averages
	"load-avg?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets the system load average over the last 1, 5, and 15 minutes.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			v, err := load.Avg()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "load-avg?")
			}
			r := env.NewDict(make(map[string]any, 3))
			r.Data["1"] = *env.NewDecimal(v.Load1)
			r.Data["5"] = *env.NewDecimal(v.Load5)
			r.Data["15"] = *env.NewDecimal(v.Load15)
			return *r
		},
	},
	// Args:
	// * none
	// Returns:
	// * dictionary containing information about virtual memory (total, free, used-percent)
	"virtual-memory?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets information about virtual memory usage.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			v, err := mem.VirtualMemory()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "virtual-memory?")
			}
			r := env.NewDict(make(map[string]any, 3))
			r.Data["total"] = *env.NewInteger(int64(v.Total))
			r.Data["free"] = *env.NewInteger(int64(v.Free))
			r.Data["used-percent"] = *env.NewDecimal(v.UsedPercent)
			return *r
		},
	},
	// Args:
	// * none
	// Returns:
	// * table containing disk usage information for all partitions
	"disk-usage?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets disk usage information for all partitions.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			partitions, err := disk.Partitions(true)
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "disk-usage?")
			}
			s := env.NewTable([]string{"Filesystem", "Size", "Used", "Available", "Capacity", "iused", "ifree", "%iused", "Mounted on"})
			for _, partition := range partitions {
				usage, err := disk.Usage(partition.Mountpoint)
				if err != nil {
					return evaldo.MakeBuiltinError(ps, err.Error(), "disk-usage?")
				}
				vals := []any{
					*env.NewString(partition.Device),
					*env.NewInteger(int64(usage.Total)),
					*env.NewInteger(int64(usage.Used)),
					*env.NewInteger(int64(usage.Free)),
					*env.NewDecimal(usage.UsedPercent),
					*env.NewInteger(int64(usage.InodesUsed)),
					*env.NewInteger(int64(usage.InodesFree)),
					*env.NewInteger(int64(usage.InodesUsedPercent)),
					*env.NewString(usage.Path),
				}
				s.AddRow(*env.NewTableRow(vals, s))
			}
			return *s
		},
	},
	// Args:
	// * none
	// Returns:
	// * block of integers representing process IDs
	"pids?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets a list of all process IDs currently running.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			pids, err := process.Pids()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "pids?")
			}

			pids2 := make([]env.Object, len(pids))
			for i, p := range pids {
				pids2[i] = env.NewInteger(int64(p))
			}
			return *env.NewBlock(*env.NewTSeries(pids2))
		},
	},
	// Args:
	// * none
	// Returns:
	// * table containing detailed information about all running processes
	"processes\\table?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets detailed information about all running processes.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			processes, err := process.Processes()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "processes?")
			}
			s := proccesTableBase()
			for _, process := range processes {
				processTableAdd(s, process)
			}
			return *s
		},
	},
	// Returns block of native process objects for method access (.Exe?, .Name?, etc.)
	"processes?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Gets a block of native process objects (gopsutil process) for method access.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			procs, err := process.Processes()
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "processes")
			}
			items := make([]env.Object, len(procs))
			for i, p := range procs {
				items[i] = *env.NewNative(ps.Idx, p, "process")
			}
			return *env.NewBlock(*env.NewTSeries(items))
		},
	},
	// Args:
	// * pid: integer process ID
	// Returns:
	// * dictionary containing detailed information about the specified process
	"process": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Gets a native process object by PID (same as process?).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch pid := arg0.(type) {
			case env.Integer:
				proc, err := process.NewProcess(int32(pid.Value))
				if err != nil {
					return evaldo.MakeBuiltinError(ps, err.Error(), "process")
				}
				return *env.NewNative(ps.Idx, proc, "process")
			default:
				return *evaldo.MakeArgError(ps, 1, []env.Type{env.IntegerType}, "process")
			}
		},
	},

	// Native process getters
	"process//Pid?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the PID of the native process.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Pid?")
			}
			p := n.Value.(*process.Process)
			return *env.NewInteger(int64(p.Pid))
		},
	},
	"process//Name?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the process name (p.Name()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Name?")
			}
			p := n.Value.(*process.Process)
			name, err := p.Name()
			if err != nil {
				return *env.NewString("<unknown>")
			}
			return *env.NewString(name)
		},
	},
	"process//Ppid?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the parent PID of the native process (p.Ppid()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Ppid?")
			}
			p := n.Value.(*process.Process)
			ppid, err := p.Ppid()
			if err != nil {
				return *env.NewString("???")
			}
			return *env.NewInteger(int64(ppid))
		},
	},
	"process//Username?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the username of the process owner (p.Username()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Username?")
			}
			p := n.Value.(*process.Process)
			u, err := p.Username()
			if err != nil {
				return *env.NewString("???")
			}
			return *env.NewString(u)
		},
	},
	"process//Uids?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns a block of numeric UIDs for the process (p.Uids()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Uids?")
			}
			p := n.Value.(*process.Process)
			uids, err := p.Uids()
			if err != nil || uids == nil {
				return *env.NewBlock(*env.NewTSeries([]env.Object{}))
			}
			items := make([]env.Object, len(uids))
			for i, id := range uids {
				items[i] = *env.NewInteger(int64(id))
			}
			return *env.NewBlock(*env.NewTSeries(items))
		},
	},
	"process//Gids?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns a block of numeric GIDs for the process (p.Gids()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Gids?")
			}
			p := n.Value.(*process.Process)
			gids, err := p.Gids()
			if err != nil || gids == nil {
				return *env.NewBlock(*env.NewTSeries([]env.Object{}))
			}
			items := make([]env.Object, len(gids))
			for i, id := range gids {
				items[i] = *env.NewInteger(int64(id))
			}
			return *env.NewBlock(*env.NewTSeries(items))
		},
	},
	"process//Exe?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the executable path (p.Exe()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Exe?")
			}
			p := n.Value.(*process.Process)
			exe, err := p.Exe()
			if err != nil {
				return *env.NewString("<permission denied / unavailable>")
			}
			return *env.NewString(exe)
		},
	},
	"process//Cmdline?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the full command line (p.Cmdline()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Cmdline?")
			}
			p := n.Value.(*process.Process)
			cl, err := p.Cmdline()
			if err != nil {
				return *env.NewString("")
			}
			return *env.NewString(cl)
		},
	},
	"process//CPU-percent?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns CPU usage percentage (p.CPUPercent()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//CPU-percent?")
			}
			p := n.Value.(*process.Process)
			v, err := p.CPUPercent()
			if err != nil {
				return *env.NewString("???")
			}
			return *env.NewDecimal(v)
		},
	},
	"process//CPU-times?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns a dict of CPU times (user, system, iowait).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//CPU-times?")
			}
			p := n.Value.(*process.Process)
			t, err := p.Times()
			if err != nil {
				return *env.NewDict(map[string]any{"error": *env.NewString(err.Error())})
			}
			d := env.NewDict(make(map[string]any, 3))
			d.Data["user"] = *env.NewDecimal(t.User)
			d.Data["system"] = *env.NewDecimal(t.System)
			d.Data["iowait"] = *env.NewDecimal(t.Iowait)
			return *d
		},
	},
	"process//Memory-percent?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns memory usage percent (p.MemoryPercent()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Memory-percent?")
			}
			p := n.Value.(*process.Process)
			v, err := p.MemoryPercent()
			if err != nil {
				return *env.NewString("???")
			}
			return *env.NewDecimal(float64(v))
		},
	},
	"process//Memory-info?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns a dict of memory info (rss, vms, and OS-specific fields when available).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Memory-info?")
			}
			p := n.Value.(*process.Process)
			mi, err := p.MemoryInfo()
			if err != nil {
				return *env.NewDict(map[string]any{"error": *env.NewString(err.Error())})
			}
			d := env.NewDict(make(map[string]any, 8))
			d.Data["rss"] = *env.NewInteger(int64(mi.RSS))
			d.Data["vms"] = *env.NewInteger(int64(mi.VMS))
			// Additional fields provided by gopsutil on this platform
			if mi.HWM != 0 {
				d.Data["hwm"] = *env.NewInteger(int64(mi.HWM))
			}
			if mi.Data != 0 {
				d.Data["data"] = *env.NewInteger(int64(mi.Data))
			}
			if mi.Stack != 0 {
				d.Data["stack"] = *env.NewInteger(int64(mi.Stack))
			}
			if mi.Locked != 0 {
				d.Data["locked"] = *env.NewInteger(int64(mi.Locked))
			}
			if mi.Swap != 0 {
				d.Data["swap"] = *env.NewInteger(int64(mi.Swap))
			}
			return *d
		},
	},
	"process//IO-counters?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns IO counters (read-count, write-count, read-bytes, write-bytes).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//IO-counters?")
			}
			p := n.Value.(*process.Process)
			io, err := p.IOCounters()
			if err != nil || io == nil {
				return *env.NewDict(map[string]any{"error": *env.NewString(func() string {
					if err != nil {
						return err.Error()
					}
					return "unavailable"
				}())})
			}
			d := env.NewDict(make(map[string]any, 4))
			d.Data["read-count"] = *env.NewInteger(int64(io.ReadCount))
			d.Data["write-count"] = *env.NewInteger(int64(io.WriteCount))
			d.Data["read-bytes"] = *env.NewInteger(int64(io.ReadBytes))
			d.Data["write-bytes"] = *env.NewInteger(int64(io.WriteBytes))
			return *d
		},
	},
	"process//Num-FDs?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns number of open file descriptors (p.NumFDs()).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Num-FDs?")
			}
			p := n.Value.(*process.Process)
			v, err := p.NumFDs()
			if err != nil {
				return *env.NewString("???")
			}
			return *env.NewInteger(int64(v))
		},
	},
	"process//Num-connections?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the number of network connections (len(p.Connections())).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			n, ok := arg0.(env.Native)
			if !ok || ps.Idx.GetWord(n.Kind.Index) != "process" {
				return evaldo.MakeBuiltinError(ps, "Expected native process", "process//Num-connections?")
			}
			p := n.Value.(*process.Process)
			conns, err := p.Connections()
			if err != nil {
				return *env.NewString("???")
			}
			return *env.NewInteger(int64(len(conns)))
		},
	},
}

func init() {
	for name, builtin := range builtins_os_psutil {
		Builtins_os[name] = builtin
	}
}

func proccesTableBase() *env.Table {
	return env.NewTable([]string{
		"User",
		"PID",
		"TTY",
		"Status",
		"%CPU",
		"%MEM",
		"VZS",
		"RSS",
		"Num Threads",
		"Num FDs",
		"Num Open Files",
		"Num Connections",
		"Started at",
		"CPU Time",
		"Command",
	})
}

func processTableAdd(s *env.Table, process *process.Process) {
	var tty env.Object
	terminal, err := process.Terminal()
	if err == nil && terminal != "" {
		tty = *env.NewString(terminal)
	} else {
		tty = *env.NewString("?")
	}

	var status env.String
	stat, err := process.Status()
	if err == nil {
		status = *env.NewString(strings.Join(stat, " "))
	} else {
		status = *env.NewString("???")
	}

	var vzs env.Object
	var rss env.Object
	memInfo, err := process.MemoryInfo()
	if err == nil {
		vzs = *env.NewInteger(int64(memInfo.VMS))
		rss = *env.NewInteger(int64(memInfo.RSS))
	} else {
		vzs = *env.NewString("???")
		rss = *env.NewString("???")
	}

	var numOpenFiles env.Object
	openFiles, err := process.OpenFiles()
	if err == nil {
		numOpenFiles = *env.NewInteger(int64(len(openFiles)))
	} else {
		numOpenFiles = *env.NewString("???")
	}

	var numConnections env.Object
	connections, err := process.Connections()
	if err == nil {
		numConnections = *env.NewInteger(int64(len(connections)))
	} else {
		numConnections = *env.NewString("???")
	}

	var startedAt env.Object
	createTime, err := process.CreateTime()
	if err == nil {
		startedAt = *env.NewDate(time.UnixMilli(createTime))
	} else {
		startedAt = *env.NewString("???")
	}

	var cpuTime env.Object
	times, err := process.Times()
	if err == nil {
		dur := time.Duration(times.User+times.System) * time.Second
		cpuTime = *env.NewString(fmt.Sprintf("%02d:%02d.%02d", int(dur.Minutes()), int(dur.Seconds())%60, int(dur.Milliseconds())%1000))
	} else {
		cpuTime = *env.NewString("???")
	}

	vals := []any{
		maybeString(process.Username),
		process.Pid,
		tty,
		status,
		maybeFloat64(process.CPUPercent),
		maybeFloat32(process.MemoryPercent),
		vzs,
		rss,
		maybeInt32(process.NumThreads),
		maybeInt32(process.NumFDs),
		numOpenFiles,
		numConnections,
		startedAt,
		cpuTime,
		maybeString(process.Cmdline),
	}
	s.AddRow(*env.NewTableRow(vals, s))
}

func maybeString(f func() (string, error)) env.Object {
	s, err := f()
	if err != nil {
		return *env.NewString("???")
	}
	return *env.NewString(s)
}

func maybeFloat64(f func() (float64, error)) env.Object {
	s, err := f()
	if err != nil {
		return *env.NewString("???")
	}
	return *env.NewDecimal(s)
}

func maybeFloat32(f func() (float32, error)) env.Object {
	s, err := f()
	if err != nil {
		return *env.NewString("???")
	}
	return *env.NewDecimal(float64(s))
}

func maybeInt32(f func() (int32, error)) env.Object {
	s, err := f()
	if err != nil {
		return *env.NewString("???")
	}
	return *env.NewInteger(int64(s))
}
