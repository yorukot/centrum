import { api, unwrap, type Schema } from '$lib/api';
import { downloadText } from '$lib/features/agents/agents';

/**
 * Tunnels: the VPN, SSH jump host or proxy configs of a competition
 * (docs/src/content/docs/server/tunnels.md). Configs are write-only: the web app sends them
 * and never keeps them, except to download one on an admin's click.
 */

export type Tunnel = Schema<'Tunnel'>;
export type TunnelKind = Schema<'TunnelKind'>;
export type TunnelSummary = Schema<'TunnelSummary'>;
export type TunnelConfigInput = Schema<'TunnelConfigInput'>;
export type TunnelServerState = Schema<'TunnelServerState'>['state'];
export type TunnelField = keyof TunnelConfigInput;

export const TUNNEL_KINDS: { value: TunnelKind; label: string; description: string }[] = [
	{
		value: 'wireguard',
		label: 'WireGuard',
		description: 'A wg-quick .conf.'
	},
	{
		value: 'openvpn',
		label: 'OpenVPN',
		description: 'An .ovpn with its certificates and keys inline.'
	},
	{
		value: 'ssh',
		label: 'SSH',
		description: 'A jump host: connections go through it.'
	},
	{
		value: 'socks5',
		label: 'SOCKS5',
		description: 'A SOCKS5 proxy.'
	},
	{
		value: 'http',
		label: 'HTTP',
		description: 'An HTTP or HTTPS proxy, through CONNECT.'
	}
];

export const TUNNEL_KIND_LABEL: Record<TunnelKind, string> = {
	wireguard: 'WireGuard',
	openvpn: 'OpenVPN',
	ssh: 'SSH',
	socks5: 'SOCKS5',
	http: 'HTTP proxy'
};

/** The config fields each kind takes (`TunnelConfigInput`); a field of another kind is 422. */
export const KIND_FIELDS: Record<TunnelKind, TunnelField[]> = {
	wireguard: ['conf'],
	openvpn: ['conf', 'username', 'password'],
	ssh: ['url', 'private_key', 'password', 'host_key'],
	socks5: ['url'],
	http: ['url']
};

/** Fields every config of its kind has: on edit they can be replaced, not cleared. */
const REQUIRED_FIELDS: TunnelField[] = ['conf', 'url'];

export function isRequiredField(field: TunnelField): boolean {
	return REQUIRED_FIELDS.includes(field);
}

/** `TunnelConfigInput.conf` maxLength. */
export const MAX_CONF_LENGTH = 65536;

/** Editable config fields. Stored values are never loaded into it. */
export type TunnelConfigForm = Record<TunnelField, string>;
/** Fields to clear on save (`null`), on edit. */
export type TunnelClears = Record<TunnelField, boolean>;

export function emptyTunnelConfigForm(): TunnelConfigForm {
	return { conf: '', username: '', password: '', url: '', private_key: '', host_key: '' };
}

export function noTunnelClears(): TunnelClears {
	return {
		conf: false,
		username: false,
		password: false,
		url: false,
		private_key: false,
		host_key: false
	};
}

/**
 * Whether the stored config has a value for the field, read from its summary: `null` when the
 * summary can't tell (an SSH tunnel has a private key, a password, or both).
 */
export function storedField(
	kind: TunnelKind,
	summary: TunnelSummary,
	field: TunnelField
): boolean | null {
	if (isRequiredField(field)) return true;
	if (field === 'host_key') return summary.host_key_fingerprint !== null;
	// An .ovpn with auth-user-pass needs both; without it, neither is stored.
	if (kind === 'openvpn') return summary.username !== null;
	return null;
}

/** Values are sent as typed, except single-line ones, which lose surrounding spaces. */
function typed(field: TunnelField, value: string): string {
	return field === 'url' || field === 'username' || field === 'host_key' ? value.trim() : value;
}

/**
 * Build `TunnelConfigInput` from the fields of the kind. A blank field is omitted, which keeps
 * the stored value on update; a cleared one is `null`.
 */
export function toTunnelConfigInput(
	kind: TunnelKind,
	form: TunnelConfigForm,
	clears: TunnelClears = noTunnelClears()
): TunnelConfigInput {
	const input: TunnelConfigInput = {};
	for (const field of KIND_FIELDS[kind]) {
		const value = typed(field, form[field]);
		if (clears[field]) input[field] = null;
		else if (value) input[field] = value;
	}
	return input;
}

/** True when the form changes the stored config (a value typed or a field cleared). */
export function changesConfig(kind: TunnelKind, form: TunnelConfigForm, clears: TunnelClears) {
	return Object.keys(toTunnelConfigInput(kind, form, clears)).length > 0;
}

/** True when a new config has what its kind needs: the `.conf`/`.ovpn` or the URL. */
export function hasRequiredFields(kind: TunnelKind, form: TunnelConfigForm): boolean {
	return KIND_FIELDS[kind].filter(isRequiredField).every((field) => !!typed(field, form[field]));
}

/** Server field messages are fragments ("is required"): lead with the field's label. */
export function fieldMessage(message: string | undefined, label: string): string | undefined {
	if (!message) return undefined;
	return /^[a-z]/.test(message) ? `${label} ${message}.` : message;
}

/** Who uses a tunnel, as the list says it. */
export function tunnelUser(tunnel: Pick<Tunnel, 'for_server' | 'supervisor'>): string {
	if (tunnel.for_server) return 'Centrum server';
	return tunnel.supervisor?.name ?? 'Not used';
}

export const SERVER_STATE_LABEL: Record<TunnelServerState, string> = {
	idle: 'Idle',
	connecting: 'Connecting',
	up: 'Connected',
	failed: 'Failed'
};

/** `GET /competitions/{competitionId}/tunnels`: by name, configs never included. */
export async function listTunnels(competitionId: string): Promise<Tunnel[]> {
	const list = await unwrap(
		api.GET('/competitions/{competitionId}/tunnels', { params: { path: { competitionId } } })
	);
	return list.items;
}

/** A file name from the tunnel's name. wg-quick names the interface after the file: 15 at most. */
function fileBase(tunnel: Pick<Tunnel, 'name' | 'kind'>): string {
	const slug =
		tunnel.name
			.toLowerCase()
			.replace(/[^a-z0-9._-]+/g, '-')
			.replace(/^[-.]+|-+$/g, '') || 'tunnel';
	return tunnel.kind === 'wireguard' ? slug.slice(0, 15) : slug;
}

/**
 * `GET /tunnels/{tunnelId}/config` (admins), saved as a file without keeping it: the `.conf`,
 * the `.ovpn` (its auth-user-pass credentials in comments at the top), or a text file with
 * the fields of an SSH tunnel or a proxy. Returns the file's name.
 */
export async function downloadTunnelConfig(
	tunnel: Pick<Tunnel, 'id' | 'name' | 'kind'>
): Promise<string> {
	const config = await unwrap(
		api.GET('/tunnels/{tunnelId}/config', { params: { path: { tunnelId: tunnel.id } } })
	);
	const base = fileBase(tunnel);
	// The .conf and the .ovpn are required by their kinds.
	if (tunnel.kind === 'wireguard') {
		downloadText(`${base}.conf`, config.conf!, 'text/plain');
		return `${base}.conf`;
	}
	if (tunnel.kind === 'openvpn') {
		const credentials = config.username
			? `# auth-user-pass: put these two lines in a file for --auth-user-pass\n# ${config.username}\n# ${config.password}\n\n`
			: '';
		downloadText(`${base}.ovpn`, credentials + config.conf!, 'text/plain');
		return `${base}.ovpn`;
	}
	const lines = [`# ${tunnel.name} (${TUNNEL_KIND_LABEL[tunnel.kind]})`];
	for (const field of KIND_FIELDS[tunnel.kind]) {
		const value = config[field];
		if (!value) continue;
		lines.push(value.includes('\n') ? `${field}:\n${value.trimEnd()}` : `${field}: ${value}`);
	}
	downloadText(`${base}.txt`, `${lines.join('\n')}\n`, 'text/plain');
	return `${base}.txt`;
}
