package mcpserver_test

import (
	"os"
	osexec "os/exec"
	"strings"
	"testing"
)

// sdkModules are the MCP SDK and the modules only it brings in.
var sdkModules = []string{
	"github.com/modelcontextprotocol/",
	"github.com/google/jsonschema-go",
	"github.com/segmentio/",
	"github.com/yosida95/uritemplate",
	"github.com/golang-jwt/jwt",
}

func linksSDK(pkgs []string) string {
	for _, p := range pkgs {
		for _, m := range sdkModules {
			if strings.HasPrefix(p, m) {
				return p
			}
		}
	}
	return ""
}

// TestAgentDoesNotLinkTheMCPSDK: the MCP SDK is for ovp-hub only (P5-c); the
// agent's size budget has no room for it, and the relay does not need it.
func TestAgentDoesNotLinkTheMCPSDK(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	goBin, err := osexec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH")
	}
	deps := func(t *testing.T, goos, tags, pkg string) []string {
		t.Helper()
		args := []string{"list", "-deps", "-f", "{{.ImportPath}}"}
		if tags != "" {
			args = append(args, "-tags", tags)
		}
		cmd := osexec.Command(goBin, append(args, "github.com/tsix2019/omniviewplus/"+pkg)...)
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("GOOS=%s go %s: %v\n%s", goos, strings.Join(args, " "), err, out)
		}
		return strings.Fields(string(out))
	}
	// The check sees the SDK where it is linked.
	if linksSDK(deps(t, "linux", "", "hub/mcpserver")) == "" {
		t.Fatal("hub/mcpserver does not link the MCP SDK: the check below proves nothing")
	}
	for _, c := range []struct{ goos, tags string }{
		{"linux", ""}, {"linux", "ovp_lite"}, {"windows", ""}, {"darwin", ""}, {"freebsd", ""},
	} {
		if p := linksSDK(deps(t, c.goos, c.tags, "agent/cmd/ovp-agent")); p != "" {
			t.Errorf("GOOS=%s tags=%q: ovp-agent links %s", c.goos, c.tags, p)
		}
	}
	// The relay has no use for it either.
	if p := linksSDK(deps(t, "linux", "", "relay/cmd/ovp-relay")); p != "" {
		t.Errorf("ovp-relay links %s", p)
	}
}
