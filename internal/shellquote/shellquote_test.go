package shellquote

import "testing"

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/opt/ovp-hub/ovp-hub": "/opt/ovp-hub/ovp-hub",
		"reset-password":       "reset-password",
		"--data-dir=/var/lib":  "--data-dir=/var/lib",
		"user@host:1,a+b%c":    "user@host:1,a+b%c",
		"":                     "''",
		"two words":            "'two words'",
		"it's":                 `'it'\''s'`,
		"$(reboot)":            "'$(reboot)'",
		"a;b":                  "'a;b'",
		"~root":                "'~root'",
		"*":                    "'*'",
		"=ls":                  "'=ls'",
		"line\nbreak":          "'line\nbreak'",
	} {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestJoin(t *testing.T) {
	if got := Join("sudo", "-u", "ovp-hub", "/opt/ovp hub/ovp-hub", "user", "reset-password", "it's me"); got !=
		`sudo -u ovp-hub '/opt/ovp hub/ovp-hub' user reset-password 'it'\''s me'` {
		t.Errorf("Join = %s", got)
	}
	if got := Join(); got != "" {
		t.Errorf("Join() = %q, want empty", got)
	}
}
