package probe

import (
	"context"

	"github.com/shirou/gopsutil/v4/process"
)

// processNames lists the names (without path) of all running processes.
func processNames(ctx context.Context) ([]string, error) {
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(procs))
	for _, p := range procs {
		if n, err := p.NameWithContext(ctx); err == nil && n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}
