// Package statuspage manages public status pages and serves their
// public, unauthenticated view.
package statuspage

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	ItemDevice  = "device"
	ItemProbe   = "probe"
	ItemHeading = "heading"

	MaxItems = 100
	MaxPages = 50
)

// Length limits in characters, as in proto/openapi.yaml (StatusPageInput,
// StatusPageItem, StatusIncidentInput). They apply to the cleaned text.
const (
	maxTitle         = 100
	maxDescription   = 2000
	maxDomain        = 253 // bytes; a valid domain is ASCII
	maxItemName      = 80
	maxIncidentTitle = 200
	maxIncidentBody  = 10000
)

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	// numericLabelRe matches a last label that makes a browser parse the
	// whole host as an IPv4 address (WHATWG URL "ends in a number").
	numericLabelRe = regexp.MustCompile(`^([0-9]+|0x[0-9a-f]*)$`)

	themes           = []string{"auto", "light", "dark"}
	incidentStatuses = []string{"investigating", "identified", "monitoring", "resolved"}
)

// Item is one entry of a status page as configured by an operator. ID is
// internal and never leaves the management API.
type Item struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type PageInput struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
}

// cleanLine removes control and bidi characters (D2) and surrounding
// spaces from single-line display text. The bidi controls are removed
// first and control characters are skipped without counting, so the cap
// of 4*max counts visible characters only: overlong input stays longer
// than max and the caller's length check rejects it, however it is
// padded, instead of it being silently cut to a valid prefix.
func cleanLine(s string, max int) string {
	return strings.TrimSpace(validate.CleanString(display.StripBidi(s), 4*max))
}

// cleanText is cleanLine for multi-line text: line breaks are kept as \n.
// CleanMultiline already skips bidi and control characters without
// counting them.
func cleanText(s string, max int) string {
	return strings.TrimSpace(display.CleanMultiline(s, 4*max))
}

// checkDomain validates a lower-cased custom domain. An IP literal is
// refused: binding the hub's own address would turn the panel into a
// status-only host for everyone who reaches it by address.
func checkDomain(d string) error {
	if len(d) > maxDomain || !domainRe.MatchString(d) {
		return errors.New("domain: must be a host name such as status.example.com, without scheme or port")
	}
	if net.ParseIP(d) != nil || numericLabelRe.MatchString(d[strings.LastIndexByte(d, '.')+1:]) {
		return errors.New("domain: must be a host name, not an IP address")
	}
	return nil
}

// Normalize cleans, trims and validates the input in place. It does not
// check that referenced devices and probes exist, nor that the domain
// differs from the hosts the panel is reached by.
func (in *PageInput) Normalize() error {
	if !slugRe.MatchString(in.Slug) {
		return fmt.Errorf("slug: must match %s", slugRe)
	}
	in.Title = cleanLine(in.Title, maxTitle)
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > maxTitle {
		return fmt.Errorf("title: need 1 to %d characters", maxTitle)
	}
	in.Description = cleanText(in.Description, maxDescription)
	if utf8.RuneCountInString(in.Description) > maxDescription {
		return fmt.Errorf("description: at most %d characters", maxDescription)
	}
	in.Domain = strings.ToLower(strings.TrimSpace(in.Domain))
	if in.Domain != "" {
		if err := checkDomain(in.Domain); err != nil {
			return err
		}
	}
	if in.Theme == "" {
		in.Theme = "auto"
	}
	if !slices.Contains(themes, in.Theme) {
		return fmt.Errorf("theme: must be one of %v", themes)
	}
	if len(in.Items) > MaxItems {
		return fmt.Errorf("items: at most %d items", MaxItems)
	}
	if in.Items == nil {
		in.Items = []Item{}
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.Name = cleanLine(it.Name, maxItemName)
		// The name is required: a public page must never fall back to an
		// internal device or probe name.
		if n := utf8.RuneCountInString(it.Name); n < 1 || n > maxItemName {
			return fmt.Errorf("items[%d].name: need 1 to %d characters", i, maxItemName)
		}
		switch it.Type {
		case ItemHeading:
			it.ID = 0
		case ItemDevice, ItemProbe:
			if it.ID < 1 {
				return fmt.Errorf("items[%d].id: must be a positive %s id", i, it.Type)
			}
		default:
			return fmt.Errorf("items[%d].type: must be device, probe or heading", i)
		}
	}
	return nil
}

type IncidentInput struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	Body   string `json:"body"`
}

// Normalize cleans, trims and validates the input in place. The body is
// plain multi-line text.
func (in *IncidentInput) Normalize() error {
	in.Title = cleanLine(in.Title, maxIncidentTitle)
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > maxIncidentTitle {
		return fmt.Errorf("title: need 1 to %d characters", maxIncidentTitle)
	}
	if !slices.Contains(incidentStatuses, in.Status) {
		return fmt.Errorf("status: must be one of %v", incidentStatuses)
	}
	in.Body = cleanText(in.Body, maxIncidentBody)
	if utf8.RuneCountInString(in.Body) > maxIncidentBody {
		return fmt.Errorf("body: at most %d characters", maxIncidentBody)
	}
	return nil
}

// hostOnly lower-cases a Host header value and strips the port and a
// trailing dot.
func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}

// publicURLHost returns the host of the hub's public URL in hostOnly
// form, or "" when it is unset or unparsable.
func publicURLHost(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}
