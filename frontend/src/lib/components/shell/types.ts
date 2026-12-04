import type { Schema } from '$lib/api';

/**
 * Data the app shell (sidebar, workspace menu) renders. Loaded by
 * `src/routes/(app)/+layout.ts` into `$lib/stores/app.svelte.ts` (`app.shell`).
 */
export interface ShellUser {
	id: string;
	name: string;
	email: string;
	/** Gravatar (or other) URL from the server (`userAvatarUrl`); initials when null. */
	avatarUrl: string | null;
}

export interface ShellWorkspace {
	id: string;
	name: string;
}

export interface ShellCompetition {
	id: string;
	name: string;
	/** Total challenges (All challenges count). */
	total: number;
	/** Challenges are created by hand (no provider): offers "New challenge". */
	manual: boolean;
	/** The competition's challenges (sidebar list with progress states). */
	challenges: Schema<'ChallengeSummary'>[];
}

export interface ShellData {
	user: ShellUser;
	workspace: ShellWorkspace;
	/** The workspace's active competitions (rail switcher). */
	competitions: { id: string; name: string }[];
	/** Flags waiting for a human (Flags badge); null when unknown or unavailable. */
	openFlags: number | null;
	/** The competition expanded in the sidebar (selection.competitionId), if any. */
	competition: ShellCompetition | null;
}
