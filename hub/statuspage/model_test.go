package statuspage

import (
	"strings"
	"testing"
)

func validPage() PageInput {
	return PageInput{Slug: "main", Title: "Main", Items: []Item{
		{Type: ItemHeading, ID: 42, Name: " Core "},
		{Type: ItemDevice, ID: 5, Name: "Public API"},
		{Type: ItemProbe, ID: 8, Name: "Website"},
	}}
}

func TestPageInputNormalize(t *testing.T) {
	in := validPage()
	in.Title = "  Main  "
	in.Domain = "  Status.Example.TEST "
	if err := in.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if in.Title != "Main" || in.Domain != "status.example.test" || in.Theme != "auto" {
		t.Fatalf("normalised: %+v", in)
	}
	if in.Items[0].ID != 0 || in.Items[0].Name != "Core" {
		t.Fatalf("heading not normalised: %+v", in.Items[0])
	}

	empty := PageInput{Slug: "a", Title: "A"}
	if err := empty.Normalize(); err != nil || empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("missing items: %+v, %v", empty.Items, err)
	}
}

// TestPageInputNormalizeCleansDisplayText covers D2 on the public surface
// (A11-1): every text a public page shows loses bidi and control
// characters; the description keeps its line breaks.
func TestPageInputNormalizeCleansDisplayText(t *testing.T) {
	in := validPage()
	in.Title = " T\u202Egnp.exe\x07 "
	in.Description = "line1\r\nline2\u0007\n\u2066line3\u2069\t"
	in.Items[0].Name = "Co\u202Dre\x1b"
	in.Items[1].Name = "x\u202Ey"
	in.Items[2].Name = "Web\tsite\n"
	if err := in.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if in.Title != "Tgnp.exe" {
		t.Errorf("title = %q", in.Title)
	}
	if in.Description != "line1\nline2\nline3" {
		t.Errorf("description = %q", in.Description)
	}
	if got := []string{in.Items[0].Name, in.Items[1].Name, in.Items[2].Name}; got[0] != "Core" || got[1] != "xy" || got[2] != "Website" {
		t.Errorf("item names = %q", got)
	}

	// The length limits apply to the cleaned text: invisible characters
	// neither push valid input over the limit nor make blank input valid.
	long := validPage()
	long.Title = strings.Repeat("t", 100) + strings.Repeat("\u202E", 50)
	long.Items[1].Name = strings.Repeat("n", 80) + "\u2066\u2069"
	long.Description = strings.Repeat("d", 2000) + "\x07\x07"
	if err := long.Normalize(); err != nil {
		t.Errorf("cleaned text within the limits rejected: %v", err)
	}
	blank := validPage()
	blank.Title = "\u202E\u202C\x00"
	if err := blank.Normalize(); err == nil || !strings.Contains(err.Error(), "title") {
		t.Errorf("title of only invisible characters: err = %v", err)
	}
	blankItem := validPage()
	blankItem.Items[1].Name = "\u2066 \u2069"
	if err := blankItem.Normalize(); err == nil || !strings.Contains(err.Error(), "items[1].name") {
		t.Errorf("item name of only invisible characters: err = %v", err)
	}
}

// TestNormalizeRejectsBidiPaddedOverlongText: bidi controls between the
// visible characters do not count towards the cleaning cap, so overlong
// text padded with them is rejected rather than silently cut to a valid
// prefix.
func TestNormalizeRejectsBidiPaddedOverlongText(t *testing.T) {
	pad := func(max int) string {
		return strings.Repeat("a", max/2) + strings.Repeat("\u202E", 4*max) + strings.Repeat("b", max/2+1)
	}
	title := validPage()
	title.Title = pad(maxTitle)
	if err := title.Normalize(); err == nil || !strings.Contains(err.Error(), "title") {
		t.Errorf("padded title: err = %v, title %q", err, title.Title)
	}
	name := validPage()
	name.Items[1].Name = pad(maxItemName)
	if err := name.Normalize(); err == nil || !strings.Contains(err.Error(), "items[1].name") {
		t.Errorf("padded item name: err = %v", err)
	}
	desc := validPage()
	desc.Description = pad(maxDescription)
	if err := desc.Normalize(); err == nil || !strings.Contains(err.Error(), "description") {
		t.Errorf("padded description: err = %v", err)
	}
	inc := IncidentInput{Title: pad(maxIncidentTitle), Status: "resolved"}
	if err := inc.Normalize(); err == nil || !strings.Contains(err.Error(), "title") {
		t.Errorf("padded incident title: err = %v", err)
	}
	body := IncidentInput{Title: "x", Status: "resolved", Body: pad(maxIncidentBody)}
	if err := body.Normalize(); err == nil || !strings.Contains(err.Error(), "body") {
		t.Errorf("padded incident body: err = %v", err)
	}
	// Within the limit, the padding is simply removed.
	ok := validPage()
	ok.Title = "a" + strings.Repeat("\u202E", 1000) + "b"
	if err := ok.Normalize(); err != nil || ok.Title != "ab" {
		t.Errorf("padded short title: %q, %v", ok.Title, err)
	}
}

func TestPageInputNormalizeRejects(t *testing.T) {
	manyItems := make([]Item, MaxItems+1)
	for i := range manyItems {
		manyItems[i] = Item{Type: ItemHeading, Name: "h"}
	}
	cases := []struct {
		name    string
		mutate  func(in *PageInput)
		wantErr string
	}{
		{"upper-case slug", func(in *PageInput) { in.Slug = "Main" }, "slug"},
		{"empty slug", func(in *PageInput) { in.Slug = "" }, "slug"},
		{"slug with a slash", func(in *PageInput) { in.Slug = "a/b" }, "slug"},
		{"slug too long", func(in *PageInput) { in.Slug = strings.Repeat("a", 41) }, "slug"},
		{"blank title", func(in *PageInput) { in.Title = "   " }, "title"},
		{"title too long", func(in *PageInput) { in.Title = strings.Repeat("t", 101) }, "title"},
		{"description too long", func(in *PageInput) { in.Description = strings.Repeat("d", 2001) }, "description"},
		{"unknown theme", func(in *PageInput) { in.Theme = "neon" }, "theme"},
		{"domain with a port", func(in *PageInput) { in.Domain = "status.example.test:8443" }, "domain"},
		{"domain with a scheme", func(in *PageInput) { in.Domain = "https://status.example.test" }, "domain"},
		{"domain without a dot", func(in *PageInput) { in.Domain = "localhost" }, "domain"},
		{"domain with a space", func(in *PageInput) { in.Domain = "status example.test" }, "domain"},
		{"too many items", func(in *PageInput) { in.Items = manyItems }, "items"},
		{"unknown item type", func(in *PageInput) { in.Items[1].Type = "group" }, "items[1].type"},
		{"blank item name", func(in *PageInput) { in.Items[1].Name = "  " }, "items[1].name"},
		{"item name too long", func(in *PageInput) { in.Items[2].Name = strings.Repeat("n", 81) }, "items[2].name"},
		{"device without an id", func(in *PageInput) { in.Items[1].ID = 0 }, "items[1].id"},
		{"probe with a negative id", func(in *PageInput) { in.Items[2].ID = -1 }, "items[2].id"},
		// A11-2: an IP literal would turn the panel into a status-only
		// host for everyone who reaches it by address.
		{"IPv4 literal domain", func(in *PageInput) { in.Domain = "10.0.0.5" }, "domain"},
		{"IPv4 literal domain with a trailing dot", func(in *PageInput) { in.Domain = "192.168.1.20." }, "domain"},
		{"IPv6 literal domain", func(in *PageInput) { in.Domain = "[::1]" }, "domain"},
		{"numeric last label", func(in *PageInput) { in.Domain = "10.1" }, "domain"},
		{"domain too long", func(in *PageInput) {
			in.Domain = strings.Repeat(strings.Repeat("a", 63)+".", 4) + "test" // 260 bytes
		}, "domain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validPage()
			tc.mutate(&in)
			err := in.Normalize()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestIncidentInputNormalize(t *testing.T) {
	ok := IncidentInput{Title: "  Outage  ", Status: "investigating"}
	if err := ok.Normalize(); err != nil || ok.Title != "Outage" {
		t.Fatalf("valid incident: %+v, %v", ok, err)
	}
	cases := []struct {
		name    string
		in      IncidentInput
		wantErr string
	}{
		{"blank title", IncidentInput{Title: " ", Status: "resolved"}, "title"},
		{"title too long", IncidentInput{Title: strings.Repeat("t", 201), Status: "resolved"}, "title"},
		{"unknown status", IncidentInput{Title: "x", Status: "closed"}, "status"},
		{"missing status", IncidentInput{Title: "x"}, "status"},
		{"body too long", IncidentInput{Title: "x", Status: "resolved", Body: strings.Repeat("b", 10001)}, "body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Normalize()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// TestIncidentInputNormalizeCleansDisplayText: incident text is public
// (A11-1); the body is multi-line and keeps its line breaks.
func TestIncidentInputNormalizeCleansDisplayText(t *testing.T) {
	in := IncidentInput{Title: "Out\u202Eage\x07", Status: "monitoring", Body: "We are\r\nlooking\u2066 into\x1b[31m it.\rMore\u0085 soon.\n"}
	if err := in.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if in.Title != "Outage" || in.Body != "We are\nlooking into[31m it.\nMore soon." {
		t.Fatalf("cleaned: title %q, body %q", in.Title, in.Body)
	}
	long := IncidentInput{Title: "x", Status: "resolved", Body: strings.Repeat("b", 10000) + "\u202E\x07"}
	if err := long.Normalize(); err != nil {
		t.Errorf("cleaned body within the limit rejected: %v", err)
	}
	blank := IncidentInput{Title: "\u202E\x00", Status: "resolved"}
	if err := blank.Normalize(); err == nil || !strings.Contains(err.Error(), "title") {
		t.Errorf("title of only invisible characters: err = %v", err)
	}
}

func TestHostOnly(t *testing.T) {
	cases := map[string]string{
		"Status.Example.TEST":      "status.example.test",
		"status.example.test:8443": "status.example.test",
		"status.example.test.":     "status.example.test",
		"[::1]:4399":               "::1",
		"127.0.0.1:4399":           "127.0.0.1",
		"":                         "",
	}
	for in, want := range cases {
		if got := hostOnly(in); got != want {
			t.Errorf("hostOnly(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPublicURLHost(t *testing.T) {
	cases := map[string]string{
		"":                                  "",
		"https://hub.example.test":          "hub.example.test",
		"https://Hub.Example.TEST:8443/ovp": "hub.example.test",
		"http://hub.example.test.:80":       "hub.example.test",
		"https://[2001:db8::1]:4399":        "2001:db8::1",
		"::not a url":                       "",
	}
	for in, want := range cases {
		if got := publicURLHost(in); got != want {
			t.Errorf("publicURLHost(%q) = %q, want %q", in, got, want)
		}
	}
}
