// rpcd ucode plugin: ubus object luci.omniviewplus for the LuCI settings page.
// It only reads the agent's status file, checks whether the agent's state
// file exists (never reading it) and runs "ovp-agent version" with a fixed
// command line; its methods take no arguments, so nothing from a request
// reaches a file name or a command.
// https://github.com/tsix2019/omniviewplus

'use strict';

import { lstat, readfile, popen } from 'fs';

const STATUS_FILE = '/var/run/ovp-agent/status.json';
// Written by the agent at enrollment; holds the device token.
const STATE_FILE = '/etc/omniviewplus/state.json';
const AGENT_VERSION_CMD = '/usr/bin/ovp-agent version 2>/dev/null';

// The agent writes a few hundred bytes; a larger file is not its file.
const MAX_STATUS_BYTES = 65536;

function int_or_zero(v) {
	return type(v) == 'int' ? v : 0;
}

function string_or_empty(v) {
	return type(v) == 'string' ? v : '';
}

// The status file stays in /var/run after the agent stops, so a pid is only
// trusted when that process still exists and is ovp-agent.
function agent_alive(pid) {
	if (type(pid) != 'int' || pid <= 0)
		return false;

	const comm = readfile('/proc/' + pid + '/comm');

	return comm != null && trim(comm) == 'ovp-agent';
}

// enrolled is the init script's test [ -s STATE_FILE ], without following a
// symlink: the agent has enrolled and starts without a token in UCI (P3-u).
// Only the file's type and size are looked at, never its contents.
function enrolled() {
	const info = lstat(STATE_FILE);

	return info != null && info.type == 'file' && info.size > 0;
}

function unreadable(is_enrolled) {
	return { running: false, enrolled: is_enrolled, last_error: 'unreadable status file' };
}

function status() {
	const is_enrolled = enrolled();
	const info = lstat(STATUS_FILE);

	if (info == null)
		return { running: false, enrolled: is_enrolled };

	// Only a regular file of the agent's size is read: no symlink, and no
	// FIFO that would block rpcd.
	if (info.type != 'file' || info.size > MAX_STATUS_BYTES)
		return unreadable(is_enrolled);

	const raw = readfile(STATUS_FILE, MAX_STATUS_BYTES);

	if (raw == null)
		return unreadable(is_enrolled);

	let st = null;

	try {
		st = json(raw);
	}
	catch (e) {
		st = null;
	}

	if (type(st) != 'object')
		return unreadable(is_enrolled);

	const running = agent_alive(st.pid);

	return {
		running: running,
		connected: running && st.connected === true,
		pid: int_or_zero(st.pid),
		device_id: int_or_zero(st.device_id),
		version: string_or_empty(st.version),
		hub: string_or_empty(st.hub),
		last_error: string_or_empty(st.last_error),
		last_report_at: int_or_zero(st.last_report_at),
		updated_at: int_or_zero(st.updated_at),
		enrolled: is_enrolled
	};
}

// version returns the version from the first line of "ovp-agent version",
// "ovp-agent 0.5.0 (commit ..., built ...)", or "" when there is none.
function version() {
	const fd = popen(AGENT_VERSION_CMD, 'r');

	if (!fd)
		return { version: '' };

	const out = fd.read('all');

	fd.close();

	const m = match(out || '', /^ovp-agent ([0-9A-Za-z.+~-]+)/);

	return { version: m ? m[1] : '' };
}

const methods = {
	status: {
		call: function(request) {
			return status();
		}
	},

	version: {
		call: function(request) {
			return version();
		}
	}
};

return { 'luci.omniviewplus': methods };
