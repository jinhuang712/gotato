package mcppool

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Processes says what the process of each running server uses now, by the
// server's name. A server that is stopped, or on another machine, has none.
// Every Session shares one process a server, so the numbers are of them all.
func (p *Pool) Processes(ctx context.Context) map[string]contract.MCPProcess {
	pids := p.pids()
	if len(pids) == 0 {
		return nil
	}
	rows, out := processRows(ctx), map[string]contract.MCPProcess{}
	for name, pid := range pids {
		if process := processOf(rows, pid); process != nil {
			out[name] = *process
		}
	}
	return out
}

func (p *Pool) pids() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	pids := map[string]int{}
	for name, s := range p.live {
		if s.set == nil {
			continue
		}
		if pid := s.set.PID(); pid != 0 {
			pids[name] = pid
		}
	}
	return pids
}

// processRow is one process as ps lists it.
type processRow struct {
	pid, parent int
	// memory is the resident memory in bytes, and cpu the share of one core in
	// percent.
	memory int64
	cpu    float64
}

// psTimeout bounds one listing of the processes of the machine.
const psTimeout = 2 * time.Second

// processRows lists the processes of the machine. It is nil where ps is
// missing, such as on Windows.
func processRows(ctx context.Context) []processRow {
	// [LIVENESS] a ps that hangs does not hold the request.
	ctx, cancel := context.WithTimeout(ctx, psTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,rss=,pcpu=")
	// The numbers are written with a point whatever the person's language is.
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseProcesses(out)
}

// bytesPerKilobyte is the unit ps gives memory in.
const bytesPerKilobyte = 1024

// parseProcesses reads the lines "pid ppid rss pcpu". One it cannot read is
// left out.
func parseProcesses(out []byte) []processRow {
	var rows []processRow
	for lines := bufio.NewScanner(bytes.NewReader(out)); lines.Scan(); {
		if row, ok := parseProcess(strings.Fields(lines.Text())); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func parseProcess(fields []string) (processRow, bool) {
	const columns = 4
	if len(fields) != columns {
		return processRow{}, false
	}
	pid, pidErr := strconv.Atoi(fields[0])
	parent, parentErr := strconv.Atoi(fields[1])
	memory, memoryErr := strconv.ParseInt(fields[2], 10, 64)
	cpu, cpuErr := strconv.ParseFloat(fields[3], 64)
	if pidErr != nil || parentErr != nil || memoryErr != nil || cpuErr != nil {
		return processRow{}, false
	}
	return processRow{pid: pid, parent: parent, memory: memory * bytesPerKilobyte, cpu: cpu}, true
}

// processOf sums the process pid and all it started: a server begun through a
// launcher such as npx does its work in a child. It is nil when pid is gone.
func processOf(rows []processRow, pid int) *contract.MCPProcess {
	children := map[int][]processRow{}
	var found *contract.MCPProcess
	add := func(row processRow) {
		found.MemoryBytes += row.memory
		found.CPUPercent += row.cpu
	}
	for _, row := range rows {
		if row.pid == pid {
			found = &contract.MCPProcess{PID: pid}
			add(row)
		} else {
			children[row.parent] = append(children[row.parent], row)
		}
	}
	if found == nil {
		return nil
	}
	for next := []int{pid}; len(next) > 0; next = next[1:] {
		for _, row := range children[next[0]] {
			add(row)
			next = append(next, row.pid)
		}
		delete(children, next[0])
	}
	return found
}
