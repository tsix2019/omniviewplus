//go:build !ovp_lite

package collector

func init() {
	Register(newGPU())
	Register(newSmart())
}
