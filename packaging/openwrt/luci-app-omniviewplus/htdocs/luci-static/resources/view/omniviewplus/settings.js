'use strict';
'require view';
'require form';
'require poll';
'require rpc';
'require uci';
'require ui';
'require omniviewplus.util as util';

// Settings page of the OmniViewPlus agent (Services -> OmniViewPlus).
// Every system access goes through the rpcd ucode object luci.omniviewplus;
// the page runs no commands through LuCI's fs module (LuCI ACL rules since
// OpenWrt 24.10).
//
// Text from the status file is only ever set as textContent: LuCI's E()
// parses a lone string child as HTML.

const callStatus = rpc.declare({
	object: 'luci.omniviewplus',
	method: 'status',
	expect: { '': {} }
});

const callVersion = rpc.declare({
	object: 'luci.omniviewplus',
	method: 'version',
	expect: { version: '' }
});

// Options whose validity depends on other options of the section.
const LINKED = ['hub', 'token', 'enroll_token'];

// What the last status reply said about the agent. enrolled: the agent has
// saved a device token in its state file and can start without a token in
// UCI (P3-u). A device token stored in UCI also shows as enrolled in the
// status (I-1), but is checked through tokenKept, which sees it cleared.
const agent = { enrolled: false };

function revalidate(section, sectionId) {
	LINKED.forEach(function(name) {
		const el = section.getUIElement(sectionId, name);
		if (el)
			el.triggerValidation();
	});
}

function trimmed(value) {
	return String(value == null ? '' : value).trim();
}

function storedToken(sectionId, name) {
	return trimmed(uci.get('omniviewplus', sectionId, name)) !== '';
}

// tokenKept tells whether option name holds a token after saving the form.
function tokenKept(section, sectionId, name) {
	return util.tokenAfterSave(uci.get('omniviewplus', sectionId, name),
		section.formvalue(sectionId, name),
		section.formvalue(sectionId, name + '_clear') === '1');
}

// tokenOption adds a token field that never shows the stored token: it
// starts empty, its placeholder tells whether a token is stored, a typed
// value replaces it and an empty field keeps it. The check box below it,
// shown only while a token is stored, removes it on save.
function tokenOption(s, name, title, description, clearTitle) {
	const o = s.option(form.Value, name, title, description);
	o.password = true;
	o.rmempty = true;
	o.cfgvalue = function(sectionId) {
		return '';
	};
	o.renderWidget = function(sectionId, optionIndex, cfgvalue) {
		this.placeholder = storedToken(sectionId, name) ? _('Stored (hidden); leave empty to keep it') : _('Not set');
		return form.Value.prototype.renderWidget.apply(this, [sectionId, optionIndex, '']);
	};
	o.validate = function(sectionId, value) {
		if (trimmed(value) !== '' && !util.isToken(value))
			return _('Use only letters, digits, _ and -');
		if (s.formvalue(sectionId, 'enabled') !== '1')
			return true;
		if (util.canEnable(agent.enrolled, tokenKept(s, sectionId, 'token'), tokenKept(s, sectionId, 'enroll_token')))
			return true;
		return _('Enter a device token or an enrollment token');
	};
	// LuCI calls write for any value other than '', blanks included. Blanks
	// keep the stored token, as validate assumed.
	o.write = function(sectionId, value) {
		if (trimmed(value) === '')
			return this.remove(sectionId);
		uci.set('omniviewplus', sectionId, name, trimmed(value));
	};
	o.remove = function(sectionId) {
		if (s.formvalue(sectionId, name + '_clear') === '1')
			uci.unset('omniviewplus', sectionId, name);
	};
	o.onchange = function(ev, sectionId) {
		revalidate(s, sectionId);
	};

	const c = s.option(form.Flag, name + '_clear', clearTitle);
	c.cfgvalue = function(sectionId) {
		return '0';
	};
	c.write = function(sectionId, value) {};
	c.remove = function(sectionId) {};
	c.checkDepends = function(sectionId) {
		return storedToken(sectionId, name) && form.Flag.prototype.checkDepends.apply(this, [sectionId]);
	};
	c.onchange = function(ev, sectionId) {
		revalidate(s, sectionId);
	};

	return o;
}

// urlError returns the message for util.urlProblem's answer, or true.
function urlError(value, anyAt) {
	switch (util.urlProblem(value, anyAt)) {
	case '':
		return true;
	case 'case':
		return _('Write http:// or https:// in lower case');
	case 'userinfo':
		return _('The address must not contain a user name or password');
	default:
		return _('The address must start with http:// or https://');
	}
}

// urlOption adds an optional http(s) address, stored without surrounding
// blanks.
function urlOption(s, name, title, description, placeholder) {
	const o = s.option(form.Value, name, title, description);
	o.placeholder = placeholder;
	o.write = function(sectionId, value) {
		uci.set('omniviewplus', sectionId, name, trimmed(value));
	};
	return o;
}

function statusRow(label, node) {
	return E('tr', { 'class': 'tr' }, [
		E('td', { 'class': 'td left', 'width': '33%' }, [label]),
		E('td', { 'class': 'td left' }, [node])
	]);
}

return view.extend({
	// load asks for the installed version only when the status file does
	// not name it: "ovp-agent version" starts the agent binary, which is
	// slow on a small router. The 5 s poll asks for the status only.
	load: function() {
		return Promise.all([
			L.resolveDefault(callStatus(), {}).then(function(reply) {
				if (util.statusView(reply).version !== '')
					return [reply, ''];
				return L.resolveDefault(callVersion(), '').then(function(installed) {
					return [reply, installed];
				});
			}),
			uci.load('omniviewplus')
		]);
	},

	renderStatus: function(initial, installedVersion) {
		const fields = {
			state: E('span', {}, ['-']),
			connection: E('span', {}, ['-']),
			device: E('span', {}, ['-']),
			enrolled: E('span', {}, ['-']),
			version: E('span', {}, ['-']),
			error: E('span', {}, ['-'])
		};
		const panel = E('a', {
			'class': 'btn cbi-button cbi-button-action',
			'target': '_blank',
			'rel': 'noopener noreferrer',
			'style': 'display:none'
		}, [_('Open panel')]);

		const update = function(reply) {
			const st = util.statusView(reply);
			agent.enrolled = st.enrolled;
			fields.state.textContent = st.running ? _('Running') : _('Stopped');
			fields.connection.textContent = st.connected ? _('Connected') : _('Not connected');
			fields.device.textContent = st.deviceId != null ? String(st.deviceId) : '-';
			switch (util.enrollment(st.enrolled, storedToken('main', 'token'))) {
			case 'state':
				fields.enrolled.textContent = _('Enrolled: device token saved on this router');
				break;
			case 'token':
				fields.enrolled.textContent = _('Enrolled: device token stored in the settings below');
				break;
			default:
				fields.enrolled.textContent = _('Not enrolled');
			}
			fields.version.textContent = st.version || installedVersion || '-';
			fields.error.textContent = st.lastError || '-';
			const hub = st.hub || util.panelURL(uci.get('omniviewplus', 'main', 'hub'));
			if (hub) {
				panel.setAttribute('href', hub);
				panel.style.display = '';
			}
			else {
				panel.style.display = 'none';
			}
		};

		update(initial);
		poll.add(function() {
			return L.resolveDefault(callStatus(), {}).then(update);
		}, 5);

		return E('div', { 'class': 'cbi-section' }, [
			E('h3', {}, [_('Status')]),
			E('table', { 'class': 'table' }, [
				statusRow(_('Service'), fields.state),
				statusRow(_('Hub connection'), fields.connection),
				statusRow(_('Device ID'), fields.device),
				statusRow(_('Enrollment'), fields.enrolled),
				statusRow(_('Agent version'), fields.version),
				statusRow(_('Last error'), fields.error)
			]),
			E('p', {}, [panel])
		]);
	},

	renderFooter: function() {
		return E('div', { 'class': 'cbi-section' }, [
			E('p', {}, [
				_('Project'), ': ',
				E('a', { 'href': util.REPO_URL, 'target': '_blank', 'rel': 'noopener noreferrer' }, [util.REPO_URL]),
				' · ',
				_('Contact'), ': ',
				E('a', { 'href': 'mailto:' + util.CONTACT_EMAIL }, [util.CONTACT_EMAIL])
			])
		]);
	},

	render: function(data) {
		const m = new form.Map('omniviewplus', _('OmniViewPlus'),
			_('Reports this router to an OmniViewPlus hub. Enter the hub address and a device token or an enrollment token from the panel (Settings, Devices, Add device), enable the agent and press Save & Apply.'));

		const s = m.section(form.NamedSection, 'main', 'agent', _('Settings'));
		s.addremove = false;

		let o = s.option(form.Flag, 'enabled', _('Enable'));
		o.rmempty = false;
		o.default = '0';
		o.onchange = function(ev, sectionId) {
			revalidate(s, sectionId);
		};

		o = urlOption(s, 'hub', _('Hub address'),
			_('For example https://mon.example.com. Without a user name or password: the agent signs in with its token.'),
			'https://mon.example.com');
		o.validate = function(sectionId, value) {
			if (trimmed(value) === '')
				return s.formvalue(sectionId, 'enabled') === '1' ? _('Enter the hub address to enable the agent') : true;
			return urlError(value, true);
		};

		tokenOption(s, 'token', _('Device token'),
			_('Token of this one device, from the panel. A stored token is never shown; enter a new one to replace it.'),
			_('Remove the stored device token'));

		tokenOption(s, 'enroll_token', _('Enrollment token'),
			_('Token that can register many devices. Used only when there is no device token. Not needed once the agent has enrolled.'),
			_('Remove the stored enrollment token'));

		o = s.option(form.Value, 'name', _('Display name'), _('Name shown in the panel when the device registers for the first time. Empty: the host name.'));
		o.placeholder = _('Host name');

		o = s.option(form.MultiValue, 'collectors', _('Collectors'),
			_('Metrics to collect. Metrics this router cannot provide are reported as not supported. Collectors this page does not list keep their setting.'));
		o.value('host', _('Host: CPU, memory, load, uptime'));
		o.value('disk', _('Disk usage'));
		o.value('diskio', _('Disk I/O'));
		o.value('net', _('Network traffic'));
		o.value('sensors', _('Sensors: temperatures'));
		o.value('router', _('Router: WAN, connections, Wi-Fi clients, DHCP leases'));
		o.cfgvalue = function(sectionId) {
			return util.parseCollectors(uci.get('omniviewplus', sectionId, 'collectors'));
		};
		o.write = function(sectionId, value) {
			const previous = uci.get('omniviewplus', sectionId, 'collectors');
			const next = util.formatCollectors(L.toArray(value), previous);
			if (next !== previous)
				uci.set('omniviewplus', sectionId, 'collectors', next);
		};
		// LuCI calls remove when nothing is selected.
		o.remove = function(sectionId) {
			this.write(sectionId, []);
		};

		o = s.option(form.Value, 'probe_allow', _('Probe allowlist'), _('What the hub may ask this router to probe: local (this router and private networks), any, none, or a comma-separated list of addresses, networks and host names.'));
		o.value('local', 'local');
		o.value('any', 'any');
		o.value('none', 'none');
		o.default = 'local';
		o.validate = function(sectionId, value) {
			if (trimmed(value) === '' || util.isProbeAllow(value))
				return true;
			return _('Use local, any, none or a comma-separated list of addresses, networks and host names');
		};

		o = s.option(form.Flag, 'probe_write', _('Write requests in probes'),
			_('Lets multistep probes send POST, PUT and DELETE requests and request bodies to the targets the probe allowlist permits. Off: GET and HEAD only.'));
		o.rmempty = false;
		o.default = '0';

		o = s.option(form.Value, 'ca_file', _('CA file'), _('CA certificate of a hub with a self-signed certificate.'));
		o.placeholder = '/etc/ssl/certs/hub-ca.pem';
		o.validate = function(sectionId, value) {
			if (trimmed(value) === '' || util.isAbsPath(value))
				return true;
			return _('Enter an absolute path');
		};

		o = urlOption(s, 'github_mirror', _('Download mirror'),
			_('Prefix for GitHub download addresses, for example a mirror that is reachable from your network.'),
			'https://mirror.example.com');
		o.validate = function(sectionId, value) {
			return trimmed(value) === '' ? true : urlError(value, false);
		};

		o = s.option(form.Value, 'wan_ping_targets', _('WAN probe targets'),
			_('Up to 4 comma-separated IP addresses that the router collector pings through every WAN interface to measure latency and packet loss. An interface counts as WAN once it has carried the default route since the agent started; until one has, the interface named wan does.'));
		o.placeholder = '223.5.5.5,1.1.1.1';
		o.default = '223.5.5.5,1.1.1.1';
		o.validate = function(sectionId, value) {
			if (trimmed(value) === '' || util.isPingTargets(value))
				return true;
			return _('Use up to 4 comma-separated IP addresses, no host names');
		};

		o = s.option(form.ListValue, 'log_level', _('Log level'));
		o.value('debug', _('Debug'));
		o.value('info', _('Info'));
		o.value('warn', _('Warning'));
		o.value('error', _('Error'));
		o.default = 'info';

		// Per-client traffic exists only while the optional package
		// omniviewplus-agent-clients is installed: its uci-defaults script adds
		// the option (off) and removing the package deletes it again. Turning
		// it on asks first; Cancel unticks the box again.
		if (uci.get('omniviewplus', 'main', 'clients') != null) {
			o = s.option(form.Flag, 'clients', _('Report per-client traffic'),
				_('Reports the traffic of each device on this network (by MAC address) to the OmniViewPlus hub. nlbwmon measures it from connection tracking; no packets are captured and no application protocols are identified.'));
			o.rmempty = false;
			o.default = '0';
			o.onchange = function(ev, sectionId, value) {
				if (value !== '1')
					return;
				const flag = this;
				ui.showModal(_('Report per-client traffic?'), [
					E('p', {}, [_('This is the only OmniViewPlus feature that collects identifiers of the devices on your network: their MAC addresses, their IP addresses and host names (from the DHCP leases), and how much each of them downloads and uploads.')]),
					E('p', {}, [_('The hub shows this data to operators and administrators only. It never appears on public status pages, in the Prometheus export or through MCP. Administrators can hide the last three parts of every MAC address in the panel. The hub deletes it after 30 days unless OVP_RETENTION_CLIENTS says otherwise.')]),
					E('p', {}, [_('Only turn this on if you are allowed to monitor the devices on this network.')]),
					E('div', { 'class': 'right' }, [
						E('button', {
							'class': 'btn',
							'click': function() {
								// setValue fires no event. Without widget-change,
								// LuCI would still take '1' as the last value and
								// not ask again when the box is ticked once more.
								const el = flag.getUIElement(sectionId);
								el.setValue('0');
								el.node.dispatchEvent(new CustomEvent('widget-change', { bubbles: true }));
								ui.hideModal();
							}
						}, [_('Cancel')]),
						' ',
						E('button', { 'class': 'btn cbi-button-positive', 'click': ui.hideModal }, [_('Turn on')])
					])
				]);
			};
		}

		const statusNode = this.renderStatus(data[0][0], data[0][1]);
		const footer = this.renderFooter();

		return m.render().then(function(formNode) {
			return E('div', {}, [statusNode, formNode, footer]);
		});
	}
});
