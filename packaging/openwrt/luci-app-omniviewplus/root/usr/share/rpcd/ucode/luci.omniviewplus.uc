// rpcd ucode plugin: ubus object luci.omniviewplus for the LuCI settings page.
// It only reads the agent's status file and runs "ovp-agent version" with a
// fixed command line; its methods take no arguments, so nothing from a
// request reaches a file name or a command.
// https://github.com/tsix2019/omniviewplus

'use strict';

import { readfile, popen } from 'fs';

const STATUS_FILE = '/var/run/ovp-agent/status.json';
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

function status() {
	const raw = readfile(STATUS_FILE, MAX_STATUS_BYTES);

	if (raw == null)
		return { running: false };

	let st = null;

	try {
		st = json(raw);
	}
	catch (e) {
		st = null;
	}

	if (type(st) != 'object')
		return { running: false, last_error: 'unreadable status file' };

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
		updated_at: int_or_zero(st.updated_at)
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
