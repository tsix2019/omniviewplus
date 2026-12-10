//go:build !ovp_no_net

package collector

import (
	"context"
	"sort"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/tsix2019/omniviewplus/agent/internal/nic"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type nicState struct {
	rx, tx       counter
	rxAcc, txAcc uint64 // bytes since the agent started
}

type netCollector struct {
	counters       func(ctx context.Context) ([]gnet.IOCountersStat, error)
	prev           map[string]*nicState
	goneRx, goneTx uint64 // totals of interfaces that have disappeared
}

func init() {
	Register(&netCollector{
		counters: func(ctx context.Context) ([]gnet.IOCountersStat, error) {
			return gnet.IOCountersWithContext(ctx, true)
		},
		prev: map[string]*nicState{},
	})
}

func (c *netCollector) Name() string          { return "net" }
func (c *netCollector) Unsupported() []string { return nil }

func (c *netCollector) Collect(ctx context.Context, elapsed time.Duration, out []Sample) ([]Sample, error) {
	stats, err := c.counters(ctx)
	if err != nil {
		return out, err
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Name < stats[j].Name })

	var sumRx, sumTx float64
	var anyRate bool
	totalRx, totalTx := c.goneRx, c.goneTx
	present := make(map[string]bool, len(stats))

	for _, s := range stats {
		if nic.Virtual(s.Name) {
			continue
		}
		present[s.Name] = true
		st := c.prev[s.Name]
		if st == nil {
			st = &nicState{}
			c.prev[s.Name] = st
		}
		label := validate.CleanString(s.Name, maxLabelLen)

		dRx, okRx := st.rx.delta(s.BytesRecv)
		dTx, okTx := st.tx.delta(s.BytesSent)
		if okRx {
			st.rxAcc += dRx
		}
		if okTx {
			st.txAcc += dTx
		}
		if okRx && okTx {
			rx, ok1 := perSecond(dRx, elapsed)
			tx, ok2 := perSecond(dTx, elapsed)
			if ok1 && ok2 {
				out = append(out, Sample{nameNetRx, label, rx}, Sample{nameNetTx, label, tx})
				sumRx += rx
				sumTx += tx
				anyRate = true
			}
		}
		out = append(out,
			Sample{nameNetRxTotal, label, float64(st.rxAcc)},
			Sample{nameNetTxTotal, label, float64(st.txAcc)})
		totalRx += st.rxAcc
		totalTx += st.txAcc
	}

	for name, st := range c.prev {
		if !present[name] {
			c.goneRx += st.rxAcc
			c.goneTx += st.txAcc
			totalRx += st.rxAcc
			totalTx += st.txAcc
			delete(c.prev, name)
		}
	}

	if anyRate {
		out = append(out, Sample{nameNetRx, "", sumRx}, Sample{nameNetTx, "", sumTx})
	}
	out = append(out,
		Sample{nameNetRxTotal, "", float64(totalRx)},
		Sample{nameNetTxTotal, "", float64(totalTx)})
	return out, nil
}
