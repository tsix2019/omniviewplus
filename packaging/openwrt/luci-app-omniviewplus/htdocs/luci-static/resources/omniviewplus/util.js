'use strict';
'require baseclass';

// Pure helpers for view/omniviewplus/settings.js. They do not touch the DOM,
// UCI or ubus, so tests/util.test.mjs can run them under Node.

// Collectors the settings page offers: those a Linux agent registers that
// matter on a router. OVP_COLLECTORS also accepts "all" and "-name"; tokens
// apply left to right (agent/collector.Enabled). A full agent registers more
// (gpu, smart, pools, containers, services), which this page leaves as they
// are.
const COLLECTORS = ['host', 'disk', 'diskio', 'net', 'sensors', 'router'];

// The agent accepts at most this many WAN probe targets (OVP_WAN_PING_TARGETS).
const MAX_PING_TARGETS = 4;

// http(s), a non-empty authority without user info, then an optional path.
// The scheme is lower case only: the init script's hub check is case
// sensitive.
const HTTP_URL = /^https?:\/\/[^\s/?#@]+(?:[/?#]\S*)?$/;
const NET_TOKEN = /^[A-Za-z0-9._:/-]+$/;
const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
// Hub tokens are letters, digits, "_" and "-": the init script refuses
// anything else.
const TOKEN = /^[A-Za-z0-9_-]+$/;

// ipv6Groups returns the eight 16-bit groups of an IPv6 literal, or null.
function ipv6Groups(s) {
	if (s.indexOf(':') === -1 || !/^[0-9A-Fa-f:]+$/.test(s))
		return null;
	const halves = s.split('::');
	if (halves.length > 2)
		return null;
	const parts = halves.map(function(h) { return h === '' ? [] : h.split(':'); });
	const valid = parts.every(function(g) {
		return g.every(function(x) { return /^[0-9A-Fa-f]{1,4}$/.test(x); });
	});
	const count = parts[0].length + (parts.length === 2 ? parts[1].length : 0);
	if (!valid || (halves.length === 2 ? count > 7 : count !== 8))
		return null;
	const zeros = [];
	for (let i = count; i < 8; i++)
		zeros.push(0);
	const hex = function(x) { return parseInt(x, 16); };
	return parts[0].map(hex).concat(zeros, parts.length === 2 ? parts[1].map(hex) : []);
}

// pingable mirrors the agent's check: an IP literal that is neither the
// unspecified address nor multicast, and has no zone.
function pingable(s) {
	if (IPV4.test(s)) {
		const first = parseInt(s.split('.')[0], 10);
		return s !== '0.0.0.0' && (first < 224 || first > 239);
	}
	const groups = ipv6Groups(s);
	if (groups == null)
		return false;
	const unspecified = groups.every(function(g) { return g === 0; });
	return !unspecified && (groups[0] & 0xff00) !== 0xff00;
}

// text turns a UCI value (string, list or nothing) into one string.
function text(value) {
	if (Array.isArray(value))
		return value.join(',');
	return value == null ? '' : String(value);
}

function tokens(value) {
	return text(value).split(',').map(function(t) { return t.trim(); });
}

function nonEmpty(value) {
	return tokens(value).filter(function(t) { return t !== ''; });
}

function allMatch(value, re) {
	const list = tokens(value);
	return list.length > 0 && list.every(function(t) { return t !== '' && re.test(t); });
}

function offered(token) {
	return COLLECTORS.indexOf(token.charAt(0) === '-' ? token.slice(1) : token) !== -1;
}

return baseclass.extend({
	REPO_URL: 'https://github.com/tsix2019/omniviewplus',
	CONTACT_EMAIL: 'tsix2019@gmail.com',
	COLLECTORS: COLLECTORS,

	// parseCollectors turns an OVP_COLLECTORS value ("all", "all,-diskio",
	// "host,net", a UCI list) into the selected entries of COLLECTORS, in
	// that order. Like the agent it reads the tokens left to right, and an
	// empty value means "all".
	parseCollectors: function(spec) {
		let list = nonEmpty(spec);
		if (list.length === 0)
			list = ['all'];
		const on = {};
		list.forEach(function(t) {
			if (t === 'all')
				COLLECTORS.forEach(function(c) { on[c] = true; });
			else if (t.charAt(0) === '-')
				delete on[t.slice(1)];
			else if (COLLECTORS.indexOf(t) !== -1)
				on[t] = true;
		});
		return COLLECTORS.filter(function(c) { return on[c] === true; });
	},

	// formatCollectors writes a selection in the form of the stored value
	// previous. An "all" value (or none) becomes "all" minus what is not
	// selected; an explicit list stays an explicit list, so saving the page
	// never turns on collectors it does not show. Tokens naming collectors
	// the page does not show are kept as they were.
	formatCollectors: function(selected, previous) {
		const chosen = Array.isArray(selected) ? selected : [];
		const on = COLLECTORS.filter(function(c) { return chosen.indexOf(c) !== -1; });
		const prev = nonEmpty(previous);
		const lastAll = prev.lastIndexOf('all');
		const other = function(t) { return !offered(t); };

		if (prev.length === 0 || lastAll !== -1) {
			// Tokens before the last "all" have no effect.
			const keep = prev.slice(lastAll + 1).filter(other);
			const off = COLLECTORS.filter(function(c) { return on.indexOf(c) === -1; })
				.map(function(c) { return '-' + c; });
			return ['all'].concat(keep, off).join(',');
		}

		const out = on.concat(prev.filter(other));
		// An empty value would mean "all" to the agent.
		if (out.length === 0)
			return COLLECTORS.map(function(c) { return '-' + c; }).join(',');
		return out.join(',');
	},

	// isHTTPURL accepts an http(s) address (scheme in lower case) with a host
	// and without a user name or password.
	isHTTPURL: function(value) {
		return typeof value === 'string' && HTTP_URL.test(value.trim());
	},

	// urlProblem checks an http(s) address. It returns '' when the address
	// is fine, 'case' for a scheme not in lower case (HTTPS://), 'userinfo'
	// for a user name or password, and 'scheme' for anything else. With
	// anyAt every "@" counts as user info, as in the init script's hub check
	// (P3-r); otherwise only one before the path does.
	urlProblem: function(value, anyAt) {
		const v = text(value).trim();
		if (!/^https?:\/\//i.test(v))
			return 'scheme';
		if (!/^https?:\/\//.test(v))
			return 'case';
		const authority = v.replace(/^https?:\/\//, '').split(/[/?#]/)[0];
		if (anyAt ? v.indexOf('@') !== -1 : authority.indexOf('@') !== -1)
			return 'userinfo';
		return HTTP_URL.test(v) ? '' : 'scheme';
	},

	// panelURL returns the hub address without trailing slashes, or '' when
	// the value is not an http(s) address.
	panelURL: function(value) {
		return this.isHTTPURL(value) ? value.trim().replace(/\/+$/, '') : '';
	},

	// isProbeAllow accepts OVP_PROBE_ALLOW: local, any, none, or a
	// comma-separated list of those, addresses, CIDR networks and host
	// names. Like the agent, none cannot be combined with other entries.
	isProbeAllow: function(value) {
		if (value == null || !allMatch(value, NET_TOKEN))
			return false;
		const list = tokens(value);
		return list.indexOf('none') === -1 || list.length === 1;
	},

	// isPingTargets accepts OVP_WAN_PING_TARGETS like the agent does:
	// comma-separated IP addresses (no host names), empty parts ignored,
	// at least one and at most MAX_PING_TARGETS distinct addresses.
	isPingTargets: function(value) {
		const list = nonEmpty(value);
		if (list.length === 0 || !list.every(pingable))
			return false;
		const distinct = list.filter(function(t, i) { return list.indexOf(t) === i; });
		return distinct.length <= MAX_PING_TARGETS;
	},

	isAbsPath: function(value) {
		return typeof value === 'string' && /^\/\S*$/.test(value.trim());
	},

	// isToken accepts a hub token (surrounding blanks are trimmed on save).
	isToken: function(value) {
		return typeof value === 'string' && TOKEN.test(value.trim());
	},

	// hasToken is true when at least one of the two token fields is filled.
	hasToken: function(token, enrollToken) {
		return text(token).trim() !== '' || text(enrollToken).trim() !== '';
	},

	// tokenAfterSave tells whether a token is stored after saving the page:
	// a typed value replaces the stored one, an empty field keeps it, and
	// clearing removes it.
	tokenAfterSave: function(stored, typed, clearing) {
		if (text(typed).trim() !== '')
			return true;
		return clearing !== true && text(stored).trim() !== '';
	},

	// canEnable tells whether the agent can start with the tokens kept after
	// saving: it needs one of them, unless it has enrolled already and uses
	// the device token saved in its state file (P3-u, as the init script).
	canEnable: function(enrolled, tokenKept, enrollKept) {
		return enrolled === true || tokenKept === true || enrollKept === true;
	},

	// enrollment tells what the Enrollment row shows (I-1): 'state' when the
	// agent saved a device token in its state file at enrollment, 'token'
	// when a device token is stored in UCI (a router added with a device
	// token has no state file), '' otherwise. An enrollment token alone is
	// no enrolment yet.
	enrollment: function(stateEnrolled, tokenStored) {
		if (stateEnrolled === true)
			return 'state';
		return tokenStored === true ? 'token' : '';
	},

	// statusView normalises the reply of ubus luci.omniviewplus status.
	statusView: function(reply) {
		const st = (reply != null && typeof reply === 'object') ? reply : {};
		const running = st.running === true;
		return {
			running: running,
			connected: running && st.connected === true,
			deviceId: (typeof st.device_id === 'number' && st.device_id > 0) ? st.device_id : null,
			version: typeof st.version === 'string' ? st.version : '',
			lastError: typeof st.last_error === 'string' ? st.last_error : '',
			hub: this.panelURL(st.hub),
			enrolled: st.enrolled === true
		};
	}
});
