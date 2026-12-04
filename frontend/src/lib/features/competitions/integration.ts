import type { Schema } from '$lib/api';

/** Provider auth modes the UI offers. */
export type AuthMode = Schema<'IntegrationAuthMode'>;
export type UserMode = Schema<'IntegrationSettings'>['user_mode'];

export const AUTH_MODES: { value: AuthMode; label: string; description: string }[] = [
	{
		value: 'token',
		label: 'API token',
		description: 'CTFd access token (Settings → Access Tokens)'
	},
	{
		value: 'session',
		label: 'Session cookie',
		description: 'The `session` cookie of a logged-in browser'
	},
	{
		value: 'password',
		label: 'Username & password',
		description: 'Centrum logs in through the CTFd login form'
	},
	{ value: 'none', label: 'None (public)', description: 'The instance allows anonymous API access' }
];

export const AUTH_MODE_LABEL: Record<AuthMode, string> = {
	token: 'API token',
	session: 'Session cookie',
	password: 'Username & password',
	none: 'None (public)'
};

export const USER_MODES: { value: UserMode; label: string; description: string }[] = [
	{ value: 'auto', label: 'Detect', description: 'Try team mode, then user mode' },
	{ value: 'teams', label: 'Teams', description: 'The CTF is played in teams' },
	{ value: 'users', label: 'Users', description: 'The CTF is played individually' }
];

/** Editable state of a provider connection form. Secrets are never pre-filled. */
export interface IntegrationForm {
	base_url: string;
	auth_mode: AuthMode;
	token: string;
	session_cookie: string;
	username: string;
	password: string;
	verify_tls: boolean;
	user_mode: UserMode;
}

export function emptyIntegrationForm(): IntegrationForm {
	return {
		base_url: '',
		auth_mode: 'token',
		token: '',
		session_cookie: '',
		username: '',
		password: '',
		verify_tls: true,
		user_mode: 'auto'
	};
}

export function integrationFormFrom(integration: Schema<'Integration'> | null): IntegrationForm {
	const form = emptyIntegrationForm();
	if (!integration) return form;
	form.base_url = integration.base_url;
	form.auth_mode = integration.auth_mode;
	form.verify_tls = integration.settings?.verify_tls ?? true;
	form.user_mode = integration.settings?.user_mode ?? 'auto';
	return form;
}

/** True when the form holds a value for every credential the auth mode needs. */
export function hasNewCredentials(form: IntegrationForm): boolean {
	switch (form.auth_mode) {
		case 'token':
			return !!form.token.trim();
		case 'session':
			return !!form.session_cookie.trim();
		case 'password':
			return !!form.username.trim() && !!form.password;
		default:
			return false;
	}
}

/**
 * Build the `IntegrationInput` body.
 * - `credentials: 'keep'` omits credentials (the server keeps what it stores),
 * - `'clear'` sends `null`,
 * - `'form'` sends the values typed for the chosen auth mode.
 */
export function toIntegrationInput(
	form: IntegrationForm,
	credentials: 'form' | 'keep' | 'clear'
): Schema<'IntegrationInput'> {
	const input: Schema<'IntegrationInput'> = {
		base_url: form.base_url.trim(),
		auth_mode: form.auth_mode,
		settings: { verify_tls: form.verify_tls, user_mode: form.user_mode }
	};
	if (credentials === 'clear') input.credentials = null;
	else if (credentials === 'form' && form.auth_mode !== 'none') {
		input.credentials =
			form.auth_mode === 'token'
				? { token: form.token.trim() }
				: form.auth_mode === 'session'
					? { session_cookie: form.session_cookie.trim() }
					: { username: form.username.trim(), password: form.password };
	}
	return input;
}

/** Host of a provider URL for compact display ("ctf.example.org"). */
export function hostOf(url: string | null | undefined): string {
	if (!url) return '';
	try {
		return new URL(url).host;
	} catch {
		return url;
	}
}

/** Re-key 422 field errors: drop a prefix such as `integration.` */
export function stripPrefix(
	errors: Record<string, string>,
	prefix: string
): Record<string, string> {
	return Object.fromEntries(
		Object.entries(errors)
			.filter(([key]) => key.startsWith(prefix))
			.map(([key, message]) => [key.slice(prefix.length), message])
	);
}

/** "60 s", "2 min", "1 h" */
export function formatInterval(seconds: number): string {
	if (seconds % 3600 === 0) return `${seconds / 3600} h`;
	if (seconds % 60 === 0) return `${seconds / 60} min`;
	return `${seconds} s`;
}
