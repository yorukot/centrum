/**
 * Avatar image of a user. The API will carry a server-computed `avatar_url` (Gravatar,
 * `?d=404` so a missing image falls back to initials) on every user object; it is read
 * only here, so nothing else changes when the field lands. Never hash emails in the
 * browser: `crypto.subtle` is unavailable on plain-HTTP origins.
 */
export function userAvatarUrl(user: object | null | undefined): string | null {
	const url = (user as { avatar_url?: unknown } | null | undefined)?.avatar_url;
	return typeof url === 'string' && url ? url : null;
}

/** Ask an image service that takes a size parameter (`s`, as Gravatar does) for `px` pixels. */
export function sizedAvatarUrl(src: string, px: number): string {
	try {
		const url = new URL(src, location.origin);
		if (!url.searchParams.has('s') && !url.hostname.endsWith('gravatar.com')) return src;
		url.searchParams.set('s', String(px));
		return url.toString();
	} catch {
		return src;
	}
}
