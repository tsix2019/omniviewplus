package validate

import (
	"strings"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestUnitName(t *testing.T) {
	good := []string{
		"nginx.service", "nginx", "ssh.socket", "user@1000.service", "getty@tty1.service",
		"systemd-journald.service", `dev-disk-by\x2duuid-0a1b.device`, "a", "foo_bar.timer", "sys-devices-virtual-net-wg0.device",
		strings.Repeat("a", 255),
	}
	for _, s := range good {
		if !UnitName(s) {
			t.Errorf("UnitName(%q) = false, want true", s)
		}
	}
	bad := []string{
		"", "-u", "--all", "-nginx.service", "a b", "a;b", "a|b", "a$(id)", "a`id`", "a/b", "../etc",
		"nginx*", "ng?nx", "[n]ginx", "a\nb", "a\x00b", "a'b", `a"b`, "a,b", "单元.service",
		strings.Repeat("a", 256),
	}
	for _, s := range bad {
		if UnitName(s) {
			t.Errorf("UnitName(%q) = true, want false", s)
		}
	}
}

func TestJournalPriority(t *testing.T) {
	names := JournalPriorities()
	want := []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("JournalPriorities() = %v", names)
	}
	names[0] = "changed"
	if JournalPriorities()[0] != "emerg" {
		t.Fatal("JournalPriorities must return a copy")
	}
	for i, n := range want {
		if !JournalPriority(n) {
			t.Errorf("JournalPriority(%q) = false", n)
		}
		if JournalPriorityName(i) != n {
			t.Errorf("JournalPriorityName(%d) = %q, want %q", i, JournalPriorityName(i), n)
		}
	}
	for _, s := range []string{"", "ERR", "error", "3", "0..3", "err..info", "-p", "warn"} {
		if JournalPriority(s) {
			t.Errorf("JournalPriority(%q) = true, want false", s)
		}
	}
	if JournalPriorityName(-1) != "" || JournalPriorityName(8) != "" {
		t.Fatal("out-of-range priority numbers must map to the empty string")
	}
}

func TestLogRequestJournal(t *testing.T) {
	ok := []*ovpv1.LogRequest{
		{StreamId: 1, Source: "journal"},
		{StreamId: 1, Source: "journal", Name: "nginx.service"},
		{StreamId: 1, Source: "journal", Name: "nginx.service", Priority: "warning", Follow: true},
		{StreamId: 1, Source: "journal", Priority: "debug", Tail: 10},
		{StreamId: 1, Source: "container", Name: "web"},
	}
	for i, r := range ok {
		if err := LogRequest(r); err != nil {
			t.Errorf("valid case %d rejected: %v", i, err)
		}
	}
	big := &ovpv1.LogRequest{StreamId: 1, Source: "journal", Tail: 999999}
	if err := LogRequest(big); err != nil || big.Tail != MaxLogTail {
		t.Fatalf("tail = %d err = %v, want clamped to %d", big.Tail, err, MaxLogTail)
	}
	bad := []*ovpv1.LogRequest{
		{StreamId: 0, Source: "journal"},
		{StreamId: 1, Source: "journal", Name: "-f"},
		{StreamId: 1, Source: "journal", Name: "a;rm -rf /"},
		{StreamId: 1, Source: "journal", Name: "nginx*"},
		{StreamId: 1, Source: "journal", Priority: "loud"},
		{StreamId: 1, Source: "journal", Priority: "0..3"},
		{StreamId: 1, Source: "container", Name: "web", Priority: "err"},
		{StreamId: 1, Source: "syslog", Name: "web"},
		{StreamId: 1, Source: "", Name: "web"},
	}
	for i, r := range bad {
		if err := LogRequest(r); err == nil {
			t.Errorf("invalid case %d accepted: %v", i, r)
		}
	}
}
