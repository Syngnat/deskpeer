'use strict';
'require view';
'require rpc';
'require ui';
'require poll';

var callStatus = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'status'
});

var callLogs = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'logs',
	params: ['lines']
});

var callInterfaces = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'interfaces'
});

var callSaveConfig = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'save_config',
	params: ['url', 'device_name', 'wol_interface', 'restart']
});

var callLogin = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'login',
	params: ['url', 'email', 'password', 'device_name', 'wol_interface']
});

var callLogout = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'logout'
});

var callService = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'service',
	params: ['action']
});

var callTestWake = rpc.declare({
	object: 'luci.deskpeer_wol',
	method: 'test_wake',
	params: ['mac', 'iface']
});

function isZhLocale() {
	var lang = (L && L.env && L.env.lang) ? String(L.env.lang).toLowerCase() : '';
	return lang.indexOf('zh') === 0 || lang === '';
}

function tr(zh, en) {
	return isZhLocale() ? zh : en;
}

function notify(msg, type) {
	ui.addNotification(null, E('p', msg), type || 'info');
}

function buildIfaceOptions(ifaces, selected) {
	var opts = [
		E('option', { value: '' }, tr('自动（全部活跃局域网口）', 'Auto (all active LAN interfaces)'))
	];
	var foundSelected = (selected === '');
	(ifaces || []).forEach(function(it) {
		if (!it || !it.name) return;
		var label = it.name;
		if (it.ipv4) label += ' (' + it.ipv4 + ')';
		if (!it.up) label += tr(' [未启用]', ' [down]');
		var attrs = { value: it.name };
		if (it.name === selected) {
			attrs.selected = 'selected';
			foundSelected = true;
		}
		opts.push(E('option', attrs, label));
	});
	if (selected && !foundSelected) {
		opts.push(E('option', { value: selected, selected: 'selected' }, selected));
	}
	return opts;
}

function renderStatusBadge(st) {
	var color = '#888';
	var text = tr('已停止', 'Stopped');
	if (st.auth_expired) {
		color = '#dc2626';
		text = tr('登录已过期（请重新登录）', 'Session expired (sign in again)');
	} else if (st.running && st.online) {
		color = '#16a34a';
		text = tr('在线运行中', 'Online & Running') + (st.pid ? ' (PID ' + st.pid + ')' : '');
	} else if (st.running) {
		color = '#d97706';
		text = tr('运行中（正在连接信令…）', 'Running (connecting to signaling…)');
	}
	return E('span', {
		style: 'display:inline-flex;align-items:center;gap:6px;font-weight:600;color:' + color + ';'
	}, [
		E('span', {
			style: 'display:inline-block;width:9px;height:9px;border-radius:50%;background:' + color + ';'
		}),
		text
	]);
}

function kvRow(label, valueNode) {
	return E('div', { 'class': 'cbi-value' }, [
		E('label', { 'class': 'cbi-value-title' }, label),
		E('div', { 'class': 'cbi-value-field', style: 'padding-top:6px;' }, [ valueNode ])
	]);
}

function formRow(label, inputEl, desc) {
	var children = [ inputEl ];
	if (desc) {
		children.push(E('div', { 'class': 'cbi-value-description' }, desc));
	}
	return E('div', { 'class': 'cbi-value' }, [
		E('label', { 'class': 'cbi-value-title' }, label),
		E('div', { 'class': 'cbi-value-field' }, children)
	]);
}

return view.extend({
	handleSaveApply: null,
	handleSave: null,
	handleReset: null,

	load: function() {
		return Promise.all([
			callStatus().catch(function(e) { return { ok: false, error: String(e) }; }),
			callInterfaces().catch(function() { return { ok: true, interfaces: [] }; }),
			callLogs(100).catch(function() { return { ok: true, text: '' }; })
		]);
	},

	render: function(data) {
		var status = data[0] || {};
		var ifaces = (data[1] && data[1].interfaces) ? data[1].interfaces : [];
		var logData = data[2] || {};

		var statusFieldsBox = E('div', {});
		var statusErrorBox = E('div', { style: 'display:none;margin-bottom:10px;padding:8px 12px;border-radius:6px;background:rgba(220,38,38,0.12);color:#dc2626;font-size:13px;' });
		var loginSection = E('div', { 'class': 'cbi-section' });
		var configSection = E('div', { 'class': 'cbi-section' });
		var lastLogText = logData.text || '';
		var logPre = E('pre', {
			style: 'max-height:280px;overflow:auto;padding:10px 12px;border-radius:6px;font-size:12px;line-height:1.45;white-space:pre-wrap;word-break:break-all;background:rgba(127,127,127,0.12);margin:0;'
		}, lastLogText || tr('暂无日志。', 'No logs yet.'));

		var showLoginForm = !status.logged_in || !!status.auth_expired;
		var actionBusy = false;

		var hasBrLan = (ifaces || []).some(function(it) { return it && it.name === 'br-lan'; });
		var defaultLoginIface = status.wol_interface || (hasBrLan ? 'br-lan' : '');

		// Login form inputs
		var loginUrlInput = E('input', {
			'class': 'cbi-input-text',
			type: 'text',
			value: status.url || '',
			placeholder: tr('留空使用官方信令服务器', 'Leave empty for official signaling server')
		});
		var loginEmailInput = E('input', {
			'class': 'cbi-input-text',
			type: 'email',
			placeholder: 'you@example.com'
		});
		var loginPassInput = E('input', {
			'class': 'cbi-input-text',
			type: 'password',
			placeholder: tr('账号密码（仅用于换取令牌，不落盘）', 'Password (used once to sign in, never stored)')
		});
		var loginNameInput = E('input', {
			'class': 'cbi-input-text',
			type: 'text',
			value: status.device_name || 'iStoreOS'
		});
		var loginIfaceSelect = E('select', { 'class': 'cbi-input-select' }, buildIfaceOptions(ifaces, defaultLoginIface));

		// Config form inputs
		var cfgUrlInput = E('input', {
			'class': 'cbi-input-text',
			type: 'text',
			value: status.url || '',
			placeholder: tr('留空使用官方信令服务器', 'Leave empty for official signaling server')
		});
		var cfgNameInput = E('input', {
			'class': 'cbi-input-text',
			type: 'text',
			value: status.device_name || 'iStoreOS'
		});
		var cfgIfaceSelect = E('select', { 'class': 'cbi-input-select' }, buildIfaceOptions(ifaces, status.wol_interface || ''));

		// Test wake inputs
		var wakeMacInput = E('input', {
			'class': 'cbi-input-text',
			type: 'text',
			placeholder: 'AA:BB:CC:DD:EE:FF'
		});
		var wakeIfaceSelect = E('select', { 'class': 'cbi-input-select' }, buildIfaceOptions(ifaces, status.wol_interface || ''));
		var wakeResultBox = E('div', { style: 'margin-top:8px;font-size:13px;' });

		// Persistent control buttons (never destroyed during 5s polling)
		var btnStartRestart = E('button', {
			'class': 'btn cbi-button cbi-button-action',
			click: function() { runSvcAction(status.running ? 'restart' : 'start'); }
		}, tr('启动服务', 'Start'));
		var btnStop = E('button', {
			'class': 'btn cbi-button cbi-button-negative',
			click: function() { runSvcAction('stop'); }
		}, tr('停止服务', 'Stop'));
		var btnAutostart = E('button', {
			'class': 'btn cbi-button cbi-button-neutral',
			click: function() { runSvcAction(status.enabled ? 'disable' : 'enable'); }
		}, tr('启用开机自启', 'Enable Autostart'));
		var btnToggleLogin = E('button', {
			'class': 'btn cbi-button cbi-button-neutral',
			click: function() {
				showLoginForm = !showLoginForm;
				syncVisibility();
			}
		}, tr('登录账号', 'Sign In'));
		var btnLogout = E('button', {
			'class': 'btn cbi-button cbi-button-reset',
			click: function() {
				if (actionBusy) return;
				if (!window.confirm(tr('确定退出当前 DeskPeer 账号并停止唤醒网关吗？', 'Sign out and stop the WoL gateway?'))) {
					return;
				}
				setActionBusy(true);
				callLogout().then(function(res) {
					if (res && res.ok) {
						notify(tr('已退出登录并停止服务。', 'Signed out and stopped service.'), 'info');
						showLoginForm = true;
						refreshAll();
					} else {
						notify(tr('退出登录失败：', 'Sign out failed: ') + ((res && res.error) || 'unknown'), 'error');
					}
				}).catch(function(err) {
					notify(tr('退出登录请求失败：', 'Sign out request failed: ') + String(err), 'error');
				}).finally(function() {
					setActionBusy(false);
				});
			}
		}, tr('退出登录', 'Sign Out'));

		var statusControlsRow = E('div', { 'class': 'cbi-value' }, [
			E('label', { 'class': 'cbi-value-title' }, tr('服务控制', 'Controls')),
			E('div', { 'class': 'cbi-value-field', style: 'display:flex;flex-wrap:wrap;gap:8px;' }, [
				btnStartRestart, btnStop, btnAutostart, btnToggleLogin, btnLogout
			])
		]);
		var statusContainer = E('div', {}, [ statusErrorBox, statusFieldsBox, statusControlsRow ]);

		function syncButtons() {
			btnStartRestart.textContent = status.running ? tr('重启服务', 'Restart') : tr('启动服务', 'Start');
			btnStartRestart.disabled = actionBusy;
			btnStop.disabled = actionBusy || !status.running;
			btnAutostart.textContent = status.enabled ? tr('禁用开机自启', 'Disable Autostart') : tr('启用开机自启', 'Enable Autostart');
			btnAutostart.disabled = actionBusy;
			btnToggleLogin.textContent = status.logged_in ? tr('切换账号 / 重新登录', 'Switch Account') : tr('登录账号', 'Sign In');
			btnToggleLogin.disabled = actionBusy;
			btnLogout.style.display = status.logged_in ? '' : 'none';
			btnLogout.disabled = actionBusy;
		}

		function setActionBusy(busy) {
			actionBusy = !!busy;
			syncButtons();
		}

		function syncIfaceSelectValue(sel, val) {
			var target = val || '';
			var hasOpt = false;
			for (var i = 0; i < sel.options.length; i++) {
				if (sel.options[i].value === target) {
					hasOpt = true;
					break;
				}
			}
			if (target && !hasOpt) {
				sel.appendChild(E('option', { value: target }, target));
			}
			sel.value = target;
		}

		function refreshAll() {
			return Promise.all([
				callStatus().catch(function(e) { return { ok: false, error: String(e) }; }),
				callLogs(100).catch(function() { return null; })
			]).then(function(res) {
				if (res[0]) {
					status = res[0];
					updateStatusUI();
				}
				if (res[1] && typeof res[1].text === 'string') {
					var nextText = res[1].text || '';
					if (nextText !== lastLogText) {
						var atBottom = (logPre.scrollHeight - logPre.scrollTop - logPre.clientHeight) < 32;
						lastLogText = nextText;
						logPre.textContent = nextText || tr('暂无日志。', 'No logs yet.');
						if (atBottom) {
							logPre.scrollTop = logPre.scrollHeight;
						}
					}
				}
			});
		}

		function runSvcAction(action) {
			if (actionBusy) return Promise.resolve();
			setActionBusy(true);
			return callService(action).then(function(res) {
				if (res && res.ok) {
					notify(tr('操作成功：', 'Action succeeded: ') + action, 'info');
				} else {
					notify(tr('操作失败：', 'Action failed: ') + ((res && res.error) || 'unknown'), 'error');
				}
				setTimeout(refreshAll, 800);
			}).catch(function(err) {
				notify(tr('请求失败：', 'Request failed: ') + String(err), 'error');
			}).finally(function() {
				setActionBusy(false);
			});
		}

		function updateStatusUI() {
			if (status && status.ok === false && status.error) {
				statusErrorBox.textContent = tr('无法读取唤醒网关状态：', 'Failed to query WoL gateway status: ') + status.error;
				statusErrorBox.style.display = '';
			} else if (status && status.auth_expired) {
				var expMsg = tr('唤醒网关登录凭证已过期，无法连接信令服务器。请在下方重新登录 DeskPeer 账号以恢复跨公网唤醒。', 'WoL gateway credentials have expired and cannot connect to signaling. Sign in below to restore remote wake.');
				if (status.last_error) expMsg += ' (' + status.last_error + ')';
				statusErrorBox.textContent = expMsg;
				statusErrorBox.style.display = '';
				showLoginForm = true;
			} else {
				statusErrorBox.style.display = 'none';
			}

			var acctColor = status.auth_expired ? '#dc2626' : (status.logged_in ? '#16a34a' : '#d97706');
			var acctText = status.auth_expired
				? tr('登录已过期（请重新登录）', 'Session expired (sign in again)')
				: (status.logged_in ? tr('已登录绑定', 'Signed in') : tr('未登录（请先在下方登录）', 'Not signed in'));

			var nodes = E('div', {}, [
				kvRow(tr('服务状态', 'Service Status'), renderStatusBadge(status)),
				kvRow(tr('账号状态', 'Account'), E('span', {
					style: 'font-weight:600;color:' + acctColor + ';'
				}, acctText)),
				kvRow(tr('开机自启', 'Autostart'), E('span', {}, status.enabled ? tr('已启用', 'Enabled') : tr('未启用', 'Disabled'))),
				kvRow(tr('网关名称 / ID', 'Gateway Name / ID'), E('span', {}, (status.device_name || '—') + (status.device_id ? ' (' + status.device_id.slice(0, 8) + ')' : ''))),
				kvRow(tr('唤醒网口', 'WoL Interface'), E('code', {}, status.wol_interface || tr('自动（全部活跃局域网口）', 'auto'))),
				kvRow(tr('信令服务', 'Signaling'), E('span', {}, status.using_custom_url ? tr('自定义自建信令', 'Custom self-hosted') : tr('官方默认节点', 'Official default')))
			]);

			while (statusFieldsBox.firstChild) {
				statusFieldsBox.removeChild(statusFieldsBox.firstChild);
			}
			statusFieldsBox.appendChild(nodes);
			syncButtons();
			syncVisibility();
		}

		function syncVisibility() {
			loginSection.style.display = showLoginForm ? '' : 'none';
			configSection.style.display = status.logged_in ? '' : 'none';
		}

		// Build Login Section
		loginSection.appendChild(E('h3', {}, tr('登录 DeskPeer 账号（绑定本软路由为唤醒网关）', 'Sign In to DeskPeer (Enroll Router as WoL Gateway)')));
		loginSection.appendChild(E('div', { 'class': 'cbi-section-descr' },
			tr('软路由仅保持出站加密信令长连接，不开放入站端口，且拒绝所有桌面 / Shell / 文件远控请求。',
			   'Maintains an outbound encrypted signaling link only; no inbound ports required, and all remote desktop/shell/file sessions are rejected.')));
		loginSection.appendChild(formRow(tr('账号邮箱', 'Email'), loginEmailInput));
		loginSection.appendChild(formRow(tr('账号密码', 'Password'), loginPassInput));
		loginSection.appendChild(formRow(tr('网关名称', 'Gateway Name'), loginNameInput,
			tr('在桌面/手机端「我的设备」中显示的名称。', 'Display name shown under My devices in DeskPeer clients.')));
		loginSection.appendChild(formRow(tr('唤醒网口', 'LAN Interface'), loginIfaceSelect,
			tr('OpenWrt / iStoreOS 局域网默认网桥通常为 br-lan。', 'Usually br-lan on OpenWrt / iStoreOS.')));
		loginSection.appendChild(formRow(tr('信令服务器（可选）', 'Signaling URL (optional)'), loginUrlInput));
		loginSection.appendChild(E('div', { 'class': 'cbi-value' }, [
			E('label', { 'class': 'cbi-value-title' }, ''),
			E('div', { 'class': 'cbi-value-field' }, [
				E('button', {
					'class': 'btn cbi-button cbi-button-positive',
					click: function(ev) {
						var email = loginEmailInput.value.trim();
						var pass = loginPassInput.value;
						if (!email || !pass) {
							notify(tr('请输入账号邮箱和密码。', 'Please enter both email and password.'), 'error');
							return;
						}
						ev.target.disabled = true;
						callLogin(
							loginUrlInput.value.trim(),
							email,
							pass,
							loginNameInput.value.trim(),
							loginIfaceSelect.value
						).then(function(res) {
							loginPassInput.value = '';
							if (res && res.ok) {
								notify(tr('登录成功！已启用开机自启并启动唤醒网关。', 'Signed in! Autostart enabled and WoL gateway started.'), 'info');
								showLoginForm = false;
								cfgUrlInput.value = loginUrlInput.value.trim();
								cfgNameInput.value = loginNameInput.value.trim();
								syncIfaceSelectValue(cfgIfaceSelect, loginIfaceSelect.value);
								syncIfaceSelectValue(wakeIfaceSelect, loginIfaceSelect.value);
								setTimeout(refreshAll, 1000);
							} else {
								notify(tr('登录失败：', 'Login failed: ') + ((res && res.error) || 'unknown'), 'error');
							}
						}).catch(function(err) {
							notify(tr('登录请求失败：', 'Login request failed: ') + String(err), 'error');
						}).finally(function() {
							ev.target.disabled = false;
						});
					}
				}, tr('登录并启动网关', 'Sign In & Start Gateway'))
			])
		]));

		// Build Config Section
		configSection.appendChild(E('h3', {}, tr('网关参数配置', 'Gateway Settings')));
		configSection.appendChild(formRow(tr('网关名称', 'Gateway Name'), cfgNameInput));
		configSection.appendChild(formRow(tr('唤醒网口', 'LAN Interface'), cfgIfaceSelect,
			tr('向该网口广播二层以太网 0x0842 魔术帧与 UDP 9 广播包。', 'Broadcasts both L2 EtherType 0x0842 and UDP port 9 magic packets on this interface.')));
		configSection.appendChild(formRow(tr('信令服务器（可选）', 'Signaling URL (optional)'), cfgUrlInput,
			tr('留空自动使用官方信令节点；自建服务端请填写 https://... 地址。', 'Leave blank for official signaling; enter https://... for self-hosted servers.')));
		configSection.appendChild(E('div', { 'class': 'cbi-value' }, [
			E('label', { 'class': 'cbi-value-title' }, ''),
			E('div', { 'class': 'cbi-value-field' }, [
				E('button', {
					'class': 'btn cbi-button cbi-button-save',
					click: function(ev) {
						ev.target.disabled = true;
						callSaveConfig(
							cfgUrlInput.value.trim(),
							cfgNameInput.value.trim(),
							cfgIfaceSelect.value,
							true
						).then(function(res) {
							if (res && res.ok) {
								notify(tr('配置已保存。', 'Configuration saved.'), 'info');
								syncIfaceSelectValue(wakeIfaceSelect, cfgIfaceSelect.value);
								setTimeout(refreshAll, 800);
							} else {
								notify(tr('保存失败：', 'Save failed: ') + ((res && res.error) || 'unknown'), 'error');
							}
						}).catch(function(err) {
							notify(tr('保存请求失败：', 'Save request failed: ') + String(err), 'error');
						}).finally(function() {
							ev.target.disabled = false;
						});
					}
				}, tr('保存并重启服务', 'Save & Restart Service'))
			])
		]));

		// Build Test Wake Section
		var testSection = E('div', { 'class': 'cbi-section' }, [
			E('h3', {}, tr('局域网唤醒测试', 'Test LAN Wake-on-LAN')),
			E('div', { 'class': 'cbi-section-descr' },
				tr('直接由本软路由向局域网内指定 MAC 地址发送魔术包，用于验证主板 BIOS 与网卡 WoL 配置是否生效。',
				   'Send a test Magic Packet directly from this router to verify your target PC BIOS & NIC Wake-on-LAN settings.')),
			formRow(tr('目标电脑 MAC 地址', 'Target MAC Address'), wakeMacInput),
			formRow(tr('发送网口', 'Send Interface'), wakeIfaceSelect),
			E('div', { 'class': 'cbi-value' }, [
				E('label', { 'class': 'cbi-value-title' }, ''),
				E('div', { 'class': 'cbi-value-field' }, [
					E('button', {
						'class': 'btn cbi-button cbi-button-action',
						click: function(ev) {
							var mac = wakeMacInput.value.trim();
							if (!mac) {
								notify(tr('请输入目标电脑的 MAC 地址。', 'Please enter a target MAC address.'), 'error');
								return;
							}
							ev.target.disabled = true;
							wakeResultBox.textContent = tr('正在发送唤醒包…', 'Sending magic packet…');
							callTestWake(mac, wakeIfaceSelect.value).then(function(res) {
								if (res && res.ok) {
									var msg = tr('唤醒包已发送：', 'Wake packet sent: ') +
										res.mac + ' · ' + res.method +
										' (L2:' + (res.sent_l2 || 0) + ' / UDP:' + (res.sent_udp || 0) + ')';
									if (res.targets && res.targets.length) {
										msg += ' [' + res.targets.join(', ') + ']';
									}
									if (res.warnings && res.warnings.length) {
										msg += ' · ' + tr('部分告警：', 'Warnings: ') + res.warnings.join('; ');
										wakeResultBox.style.color = '#d97706';
									} else {
										wakeResultBox.style.color = '#16a34a';
									}
									wakeResultBox.textContent = msg;
									notify(msg, 'info');
								} else {
									var errMsg = tr('发送失败：', 'Failed: ') + ((res && res.error) || 'unknown');
									wakeResultBox.style.color = '#dc2626';
									wakeResultBox.textContent = errMsg;
									notify(errMsg, 'error');
								}
							}).catch(function(err) {
								wakeResultBox.style.color = '#dc2626';
								wakeResultBox.textContent = String(err);
							}).finally(function() {
								ev.target.disabled = false;
							});
						}
					}, tr('立即发送测试唤醒包', 'Send Test Wake Packet')),
					wakeResultBox
				])
			])
		]);

		// Build Logs Section
		var logsSection = E('div', { 'class': 'cbi-section' }, [
			E('div', { style: 'display:flex;align-items:center;justify-content:space-between;margin-bottom:8px;' }, [
				E('h3', { style: 'margin:0;' }, tr('运行日志（/tmp/deskpeer-wol.log）', 'Runtime Logs (/tmp/deskpeer-wol.log)')),
				E('button', {
					'class': 'btn cbi-button cbi-button-neutral',
					click: function() { refreshAll(); }
				}, tr('刷新日志', 'Refresh Logs'))
			]),
			logPre
		]);

		updateStatusUI();
		poll.add(refreshAll, 5);

		return E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, tr('DeskPeer 跨公网唤醒网关', 'DeskPeer Wake-on-LAN Gateway')),
			E('div', { 'class': 'cbi-map-descr' },
				tr('常驻在 OpenWrt / iStoreOS 软路由上的轻量级 Wake-on-LAN 中继，让你在外网通过桌面端、Android 或 iOS 一键唤醒家中局域网电脑。',
				   'Lightweight Wake-on-LAN relay daemon for OpenWrt / iStoreOS, allowing DeskPeer Desktop, Android, and iOS clients to wake home LAN PCs over the internet.')),
			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, tr('运行状态', 'Status')),
				statusContainer
			]),
			loginSection,
			configSection,
			testSection,
			logsSection
		]);
	}
});
