package meta

import "testing"

func TestConstants(t *testing.T) {
	tests := []struct{ name, got, want string }{
		{"Name", Name, "OmniViewPlus"},
		{"Repo", Repo, "tsix2019/omniviewplus"},
		{"RepoURL", RepoURL, "https://github.com/tsix2019/omniviewplus"},
		{"IssuesURL", IssuesURL, "https://github.com/tsix2019/omniviewplus/issues"},
		{"SiteURL", SiteURL, "https://tsix2019.github.io/omniviewplus/"},
		{"ContactEmail", ContactEmail, "tsix2019@gmail.com"},
		{"License", License, "Apache-2.0"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestBuildDefaults(t *testing.T) {
	if Version != "dev" || Commit != "none" || Date != "unknown" {
		t.Errorf("defaults = %q, %q, %q; want dev, none, unknown", Version, Commit, Date)
	}
}

func TestVersionText(t *testing.T) {
	oldV, oldC, oldD := Version, Commit, Date
	t.Cleanup(func() { Version, Commit, Date = oldV, oldC, oldD })
	Version, Commit, Date = "0.1.0", "abc1234", "2027-01-15"

	want := "ovp-hub 0.1.0 (commit abc1234, built 2027-01-15)\n" +
		"OmniViewPlus · Apache-2.0 · https://github.com/tsix2019/omniviewplus\n" +
		"Contact: tsix2019@gmail.com\n"
	if got := VersionText("ovp-hub"); got != want {
		t.Errorf("VersionText(\"ovp-hub\") =\n%q\nwant\n%q", got, want)
	}
}
