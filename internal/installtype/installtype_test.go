package installtype

import "testing"

func TestFromEnv(t *testing.T) {
	for in, want := range map[string]string{
		"":         Binary,
		"binary":   Binary,
		"docker":   Docker,
		" Docker ": Docker,
		"package":  Package,
		"PACKAGE":  Package,
		"snap":     Binary, // unknown values fall back to binary
	} {
		if got := FromEnv(in); got != want {
			t.Errorf("FromEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectReadsEnvironment(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if got := Detect(); got != Docker {
		t.Errorf("Detect() = %q, want docker", got)
	}
	t.Setenv("OVP_INSTALL_TYPE", "")
	if got := Detect(); got != Binary {
		t.Errorf("Detect() = %q, want binary", got)
	}
}
