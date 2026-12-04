import { MediaQuery } from 'svelte/reactivity';
import { Persisted } from './persisted.svelte';

export type ThemePreference = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

/** Keep in sync with the inline script in src/app.html. */
export const THEME_STORAGE_KEY = 'centrum:theme';

const isPreference = (value: unknown): value is ThemePreference =>
	value === 'light' || value === 'dark' || value === 'system';

function urlOverride(): ThemePreference | null {
	if (typeof location === 'undefined') return null;
	const param = new URLSearchParams(location.search).get('theme');
	return isPreference(param) ? param : null;
}

class ThemeStore {
	#stored = new Persisted<ThemePreference>(THEME_STORAGE_KEY, 'system', isPreference);
	#systemDark = new MediaQuery('(prefers-color-scheme: dark)', false);
	/** `?theme=` query override for this page load (screenshots, design review). Not persisted. */
	#override = $state<ThemePreference | null>(urlOverride());

	/** What the user chose: light, dark, or follow the OS. */
	get preference(): ThemePreference {
		return this.#override ?? this.#stored.current;
	}

	set preference(value: ThemePreference) {
		this.#override = null;
		this.#stored.current = value;
	}

	/** The theme actually shown. */
	get resolved(): ResolvedTheme {
		const pref = this.preference;
		if (pref === 'system') return this.#systemDark.current ? 'dark' : 'light';
		return pref;
	}

	/** Cycle light → dark → system (used by the command palette). */
	cycle(): void {
		const order: ThemePreference[] = ['light', 'dark', 'system'];
		this.preference = order[(order.indexOf(this.preference) + 1) % order.length] ?? 'system';
	}

	/**
	 * Write the resolved theme to <html>. Call inside an `$effect` once (root layout).
	 * Transitions are suspended for one frame so colours swap instantly.
	 */
	apply(): void {
		const resolved = this.resolved;
		const root = document.documentElement;
		if (root.dataset.theme === resolved) return;
		root.dataset.themeSwitching = '';
		root.dataset.theme = resolved;
		root.style.colorScheme = resolved;
		requestAnimationFrame(() => {
			requestAnimationFrame(() => delete root.dataset.themeSwitching);
		});
	}
}

export const theme = new ThemeStore();
