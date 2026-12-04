import { isMac } from '$lib/utils/platform';

/**
 * Shortcut syntax
 * ---------------
 * A binding is one or more chords separated by spaces; a chord is keys joined by `+`.
 *
 *   'mod+k'        ⌘K on macOS, Ctrl+K elsewhere
 *   'g i'          press g, then i (within 1.5 s)
 *   'shift+enter'  modifiers: mod, ctrl, alt, shift, meta
 *   '?' '/' '['    punctuation matches the produced character; shift is implied
 *   'escape' 'enter' 'arrowup' 'arrowdown' 'space' 'backspace' 'delete' 'tab' 'home' 'end'
 *   aliases: esc, up, down, left, right, del, return, cmd, option, control
 */

const ALIASES: Record<string, string> = {
	esc: 'escape',
	up: 'arrowup',
	down: 'arrowdown',
	left: 'arrowleft',
	right: 'arrowright',
	del: 'delete',
	return: 'enter',
	cmd: 'meta',
	command: 'meta',
	option: 'alt',
	control: 'ctrl',
	spacebar: 'space',
	plus: '+'
};

const MODIFIERS = ['ctrl', 'alt', 'shift', 'meta'] as const;
type Modifier = (typeof MODIFIERS)[number];

const isPrintableSymbol = (key: string) => key.length === 1 && !/[a-z]/.test(key);

function canonicalChord(mods: Set<Modifier>, key: string): string {
	// For punctuation/digits the produced character already encodes shift ('?' vs '/').
	if (isPrintableSymbol(key)) mods.delete('shift');
	const ordered = MODIFIERS.filter((m) => mods.has(m));
	return [...ordered, key].join('+');
}

/** Parse 'mod+shift+k' into its canonical form for the current platform. */
export function normalizeChord(chord: string): string {
	const parts = chord
		.toLowerCase()
		.split('+')
		.map((p) => p.trim())
		.filter(Boolean);
	// A literal '+' key ('mod++') leaves an empty trailing part.
	if (chord.endsWith('++')) parts.push('+');
	const mods = new Set<Modifier>();
	let key = '';
	for (const raw of parts) {
		const part = ALIASES[raw] ?? raw;
		if (part === 'mod') mods.add(isMac ? 'meta' : 'ctrl');
		else if ((MODIFIERS as readonly string[]).includes(part)) mods.add(part as Modifier);
		else key = part;
	}
	return canonicalChord(mods, key);
}

/** Split a binding into normalized chords: 'g i' → ['g', 'i']. */
export function parseBinding(binding: string): string[] {
	return binding.trim().split(/\s+/).map(normalizeChord);
}

const NAMED_KEYS: Record<string, string> = {
	' ': 'space',
	spacebar: 'space',
	esc: 'escape'
};

/** Canonical chord for a keyboard event, or null for lone modifier presses. */
export function chordFromEvent(event: KeyboardEvent): string | null {
	const raw = event.key;
	if (!raw || ['Shift', 'Control', 'Alt', 'Meta', 'CapsLock', 'Dead'].includes(raw)) return null;

	let key = NAMED_KEYS[raw] ?? raw.toLowerCase();
	// Option/Alt on macOS turns letters into symbols; fall back to the physical key.
	if (event.altKey && event.code.startsWith('Key')) key = event.code.slice(3).toLowerCase();
	if (event.altKey && event.code.startsWith('Digit')) key = event.code.slice(5);

	const mods = new Set<Modifier>();
	if (event.ctrlKey) mods.add('ctrl');
	if (event.altKey) mods.add('alt');
	if (event.shiftKey) mods.add('shift');
	if (event.metaKey) mods.add('meta');
	return canonicalChord(mods, key);
}

const MAC_LABELS: Record<string, string> = {
	meta: '⌘',
	ctrl: '⌃',
	alt: '⌥',
	shift: '⇧',
	enter: '↵',
	backspace: '⌫',
	delete: '⌦',
	escape: 'Esc'
};

const OTHER_LABELS: Record<string, string> = {
	meta: 'Win',
	ctrl: 'Ctrl',
	alt: 'Alt',
	shift: 'Shift',
	enter: 'Enter',
	backspace: 'Backspace',
	delete: 'Del',
	escape: 'Esc'
};

const COMMON_LABELS: Record<string, string> = {
	arrowup: '↑',
	arrowdown: '↓',
	arrowleft: '←',
	arrowright: '→',
	space: 'Space',
	tab: 'Tab',
	home: 'Home',
	end: 'End',
	pageup: 'PgUp',
	pagedown: 'PgDn'
};

function labelFor(key: string): string {
	const platform = isMac ? MAC_LABELS : OTHER_LABELS;
	return platform[key] ?? COMMON_LABELS[key] ?? (key.length === 1 ? key.toUpperCase() : key);
}

/**
 * Display labels for a binding: one array of key caps per chord.
 * 'mod+k' → [['⌘', 'K']] on macOS, [['Ctrl', 'K']] elsewhere; 'g i' → [['G'], ['I']].
 */
export function formatBinding(binding: string): string[][] {
	return parseBinding(binding).map((chord) =>
		chord === '+' ? ['+'] : chord.split('+').map((k) => (k === '' ? '+' : labelFor(k)))
	);
}

/** Plain-text rendering for tooltips and aria labels: "⌘K", "Ctrl+K", "G then I". */
export function formatBindingText(binding: string): string {
	return formatBinding(binding)
		.map((caps) => caps.join(isMac ? '' : '+'))
		.join(' then ');
}
