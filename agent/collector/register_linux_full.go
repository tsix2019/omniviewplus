//go:build linux && !ovp_lite

package collector

func init() {
	Register(newPools())
	Register(newContainers())
	Register(newServices())
}
