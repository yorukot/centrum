<script lang="ts">
	import { goto } from '$app/navigation';
	import {
		Bot,
		Flag,
		FlagTriangleRight,
		LogOut,
		LayoutDashboard,
		ListTodo,
		Network,
		NotebookText,
		PanelLeft,
		Plus,
		Settings,
		Trophy,
		UserPlus,
		Users
	} from '@lucide/svelte';
	import { logout } from '$lib/features/teams/session';
	import { app } from '$lib/stores/app.svelte';
	import { useCommands } from '$lib/keyboard/commands.svelte';
	import { focusFilter } from '$lib/keyboard/filter';
	import { useShortcut } from '$lib/keyboard/shortcuts.svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import type { ShellData } from './types';

	/**
	 * App-shell commands and shortcuts: navigation chords (`g c/f/a/m/p/s`), filter focus,
	 * sidebar, competition.
	 */
	let { shell }: { shell: ShellData } = $props();

	// Declines (lets the key through) on pages without a filter field.
	useShortcut({
		id: 'app:filter',
		keys: '/',
		description: 'Focus the list filter',
		group: 'General',
		handler: () => focusFilter()
	});

	useCommands(() => {
		const competition = shell.competition;
		const base = competition ? `/competitions/${competition.id}` : null;
		return [
			{
				id: 'nav.competitions',
				label: 'Go to Competitions',
				group: 'Navigation',
				icon: Trophy,
				shortcut: 'g c',
				href: '/competitions',
				priority: -1
			},
			{
				id: 'nav.flags',
				label: 'Go to Flags',
				group: 'Navigation',
				icon: FlagTriangleRight,
				keywords: ['flag', 'submit', 'review', 'proposed', 'pending', 'verdict'],
				hint: shell.openFlags ? `${shell.openFlags} to review` : undefined,
				shortcut: 'g f',
				href: '/flags',
				priority: -1
			},
			{
				id: 'nav.agents',
				label: 'Go to Agents',
				group: 'Navigation',
				icon: Bot,
				shortcut: 'g a',
				href: '/agents',
				priority: -1
			},
			{
				id: 'nav.members',
				label: 'Go to Members',
				group: 'Navigation',
				icon: Users,
				shortcut: 'g m',
				href: '/members',
				priority: -1
			},
			{
				id: 'nav.prompts',
				label: 'Go to Prompts',
				group: 'Navigation',
				icon: NotebookText,
				keywords: ['prompt', 'playbook', 'snippets'],
				shortcut: 'g p',
				href: '/prompts',
				priority: -1
			},
			{
				id: 'nav.settings',
				label: 'Go to Settings',
				group: 'Navigation',
				icon: Settings,
				shortcut: 'g s',
				href: '/settings/general',
				priority: -1
			},
			...(base && competition
				? [
						{
							id: 'nav.competition.overview',
							label: `Open ${competition.name} overview`,
							group: 'Navigation',
							icon: LayoutDashboard,
							keywords: ['overview', 'dashboard'],
							href: base,
							priority: -1
						},
						{
							id: 'nav.competition.challenges',
							label: 'Open all challenges',
							group: 'Navigation',
							icon: ListTodo,
							keywords: ['challenge list'],
							href: `${base}/challenges`,
							priority: -1
						}
					]
				: []),
			{
				id: 'competition.create',
				label: 'Create competition',
				group: 'Competitions',
				icon: Plus,
				keywords: ['new', 'ctfd', 'import'],
				href: '/competitions/new',
				priority: -5
			},
			{
				id: 'agent.create',
				label: 'Create agent',
				group: 'Agents',
				icon: Bot,
				keywords: ['new agent', 'token', 'agents.md'],
				href: '/agents?new=1',
				priority: -5
			},
			{
				id: 'supervisor.create',
				label: 'Create supervisor',
				group: 'Agents',
				icon: Network,
				keywords: ['new supervisor', 'fleet', 'tmux', 'launch', 'workers'],
				href: '/agents?new=supervisor',
				priority: -5
			},
			{
				id: 'member.invite',
				label: 'Invite member',
				group: 'Members',
				icon: UserPlus,
				keywords: ['invite', 'member', 'join'],
				href: '/members?invite=1',
				priority: -6
			},
			{
				id: 'prompt.create',
				label: 'New prompt',
				group: 'Prompts',
				icon: NotebookText,
				keywords: ['create prompt', 'playbook', 'markdown'],
				href: '/prompts?new=1',
				priority: -6
			},
			...(app.competitions.length > 0
				? [
						{
							id: 'competition.switch',
							label: 'Switch competition…',
							group: 'Competitions',
							icon: Flag,
							keywords: ['competition', 'ctf', 'event'],
							placeholder: 'Choose a competition…',
							priority: -5,
							children: () =>
								app.competitions.map((c) => ({
									id: `competition.switch.${c.id}`,
									label: c.name,
									group: 'Competitions',
									icon: Flag,
									hint: c.id === shell.competition?.id ? 'Current' : undefined,
									run: async () => {
										app.selectCompetition(c.id);
										await goto(`/competitions/${c.id}/challenges`);
									}
								}))
						}
					]
				: []),
			{
				id: 'session.logout',
				label: 'Log out',
				group: 'Account',
				icon: LogOut,
				keywords: ['sign out'],
				priority: -30,
				run: () => logout()
			},
			{
				id: 'view.sidebar',
				label: 'Toggle sidebar',
				group: 'Preferences',
				icon: PanelLeft,
				shortcut: '[',
				priority: -20,
				run: () => sidebar.toggle()
			}
		];
	});
</script>
