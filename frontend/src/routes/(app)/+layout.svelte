<script lang="ts">
	import { afterNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { realtime } from '$lib/api/events';
	import AppCommands from '$lib/components/shell/AppCommands.svelte';
	import Sidebar from '$lib/components/shell/Sidebar.svelte';
	import SidebarRail from '$lib/components/shell/SidebarRail.svelte';
	import { announceProposal } from '$lib/features/flags/flags';
	import { logout } from '$lib/features/teams/session';
	import { app } from '$lib/stores/app.svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import { debounce } from '$lib/utils';

	let { children } = $props();

	// One SSE stream per tab for the workspace.
	$effect(() => {
		const teamId = app.teamId;
		if (!teamId) return;
		realtime.connect(teamId);
		return () => realtime.disconnect();
	});

	// Keep the shell (sidebar challenge list and counts) in step with the workspace's activity.
	const refreshCategories = debounce(() => void app.refreshCategories(), 800);
	const refreshChallenges = debounce(() => void app.refreshChallenges(), 800);
	const refreshCompetitions = debounce(() => void app.refreshCompetitions(), 800);
	const refreshFlagCounts = debounce(() => void app.refreshFlagCounts(), 400);

	$effect(() => {
		/** Events of the competition the sidebar shows. */
		const current = (event: { competition_id: string | null }) =>
			event.competition_id === app.competition?.id;
		const offs = [
			realtime.on('challenge.created', (e) => {
				refreshCategories();
				if (current(e)) refreshChallenges();
			}),
			realtime.on('challenge.updated', (e) => {
				refreshCategories();
				if (current(e)) refreshChallenges();
			}),
			realtime.on('participation.updated', (e) => current(e) && refreshChallenges()),
			realtime.on('message.created', (e) => current(e) && refreshChallenges()),
			realtime.on('sync.completed', () => {
				refreshCompetitions();
				refreshCategories();
				refreshChallenges();
			}),
			realtime.on('challenge.merged', () => refreshChallenges()),
			realtime.on('challenge.unmerged', () => refreshChallenges()),
			// Assignments change attached agents and `assigned_not_started` attention.
			realtime.on('agent.assigned', () => refreshChallenges()),
			// Open flags drive the Flags badge and the `flag_pending` attention reason.
			realtime.on('flag.created', (e) => {
				refreshFlagCounts();
				if (current(e)) refreshChallenges();
				announceProposal(e.data.flag, page.url.pathname);
			}),
			realtime.on('flag.updated', (e) => {
				refreshFlagCounts();
				if (current(e)) refreshChallenges();
			}),
			// No replay after a dropped stream: refetch what the shell shows.
			realtime.onReconnect(() => void app.loadWorkspaceData())
		];
		// Progress states are time-based on the server (active turns stalled without an event).
		const timer = setInterval(() => refreshChallenges(), 60_000);
		return () => {
			offs.forEach((off) => off());
			clearInterval(timer);
			refreshCategories.cancel();
			refreshChallenges.cancel();
			refreshCompetitions.cancel();
			refreshFlagCounts.cancel();
		};
	});

	afterNavigate(() => {
		sidebar.mobileOpen = false;
	});
</script>

{#snippet nav()}
	<Sidebar shell={app.shell} canInvite={app.isAdmin} onLogout={() => void logout()} />
{/snippet}

<!-- Flush frame: sidebar and content share the background, split by the sidebar's border. -->
<div class="flex h-dvh overflow-hidden bg-bg">
	{#if sidebar.narrow}
		{#if sidebar.mobileOpen}
			<button
				type="button"
				aria-label="Close sidebar"
				class="fixed inset-0 z-40 animate-fade-in bg-overlay"
				onclick={() => (sidebar.mobileOpen = false)}
			></button>
			<div class="fixed inset-y-0 left-0 z-50 animate-sheet-in bg-bg shadow-dialog">
				{@render nav()}
			</div>
		{/if}
	{:else if sidebar.collapsed}
		<SidebarRail
			shell={app.shell}
			canInvite={app.isAdmin}
			onLogout={() => void logout()}
			onSelectCompetition={(id) => {
				app.selectCompetition(id);
				void goto(`/competitions/${id}/challenges`);
			}}
		/>
	{:else}
		{@render nav()}
	{/if}

	<main class="flex min-w-0 flex-1 flex-col overflow-hidden bg-bg">
		{@render children()}
	</main>
</div>

<AppCommands shell={app.shell} />
