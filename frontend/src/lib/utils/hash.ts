/** Small, stable string hash (FNV-1a, 32 bit). */
export function hashString(value: string): number {
	let hash = 0x811c9dc5;
	for (let i = 0; i < value.length; i++) {
		hash ^= value.charCodeAt(i);
		hash = Math.imul(hash, 0x01000193);
	}
	return hash >>> 0;
}

/** Deterministic hue in [0, 360) for any string (avatars, team marks). */
export function hueFor(value: string): number {
	return hashString(value.trim().toLowerCase()) % 360;
}

/**
 * Well-known CTF categories get hand-picked, well-separated hues; anything else
 * (categories are dynamic, imported from the provider) gets a hashed hue.
 */
const CATEGORY_HUES: Record<string, number> = {
	web: 245,
	pwn: 25,
	pwnable: 25,
	binary: 25,
	exploitation: 25,
	rev: 300,
	reverse: 300,
	reversing: 300,
	'reverse engineering': 300,
	crypto: 75,
	cryptography: 75,
	forensics: 185,
	forensic: 185,
	misc: 265,
	miscellaneous: 265,
	osint: 140,
	hardware: 50,
	blockchain: 210,
	stego: 330,
	steganography: 330,
	mobile: 160,
	ppc: 110,
	programming: 110,
	ai: 285,
	ml: 285,
	cloud: 225,
	pentest: 0,
	warmup: 95,
	'sanity check': 95
};

export function categoryHue(category: string): number {
	const key = category.trim().toLowerCase();
	return CATEGORY_HUES[key] ?? hueFor(key);
}

/** Up to two initials from a display name or email. */
export function initials(name: string): string {
	const clean = name.trim().replace(/@.*$/, '');
	if (!clean) return '?';
	const parts = clean.split(/[\s._-]+/).filter(Boolean);
	const first = parts[0] ?? clean;
	if (parts.length === 1) return first.slice(0, 2).toUpperCase();
	const last = parts[parts.length - 1] ?? '';
	return ((first[0] ?? '') + (last[0] ?? '')).toUpperCase();
}
