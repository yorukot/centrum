<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import {
		Bot,
		Command as CommandIcon,
		FlagTriangleRight,
		Keyboard,
		LayoutDashboard,
		ListTodo,
		Moon,
		NotebookText,
		PanelLeft,
		Plus,
		Settings,
		Sun,
		Trophy,
		Users
	} from '@lucide/svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import type { IconComponent } from '$lib/components/ui/types';
	import { palette } from '$lib/keyboard/commands.svelte';
	import { shortcutHelp } from '$lib/keyboard/help.svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import { theme } from '$lib/stores/theme.svelte';
	import { cn } from '$lib/utils';
	import type { ShellData } from './types';
	import WorkspaceMenu from './WorkspaceMenu.svelte';

	/**
	 * The collapsed sidebar: a 52 px icon rail with the same destinations (and a few
	 * actions) as the expanded sidebar. Every button has a right-hand tooltip with its
	 * label and shortcut.
	 */
	interface Props {
		shell: ShellData;
		/** Owner or admin: the account menu offers "Invite members". */
		canInvite?: boolean;
		onLogout?: () => void;
		/** Make a competition current and open its challenge list. */
		onSelectCompetition?: (id: string) => void;
	}

	let { shell, canInvite = false, onLogout, onSelectCompetition }: Props = $props();

	const path = $derived(page.url.pathname);
	const competition = $derived(shell.competition);
	const base = $derived(competition ? `/competitions/${competition.id}` : '');

	/** Workspace primaries with attention reasons (computed by the server). */
	const attentionCount = $derived(
		(competition?.challenges ?? []).filter((c) => !c.merged_into_id && c.attention.length > 0)
			.length
	);
	/** Red only when something is blocked, as in the full sidebar. */
	const anyBlocked = $derived(
		(competition?.challenges ?? []).some(
			(c) => !c.merged_into_id && c.attention.includes('blocked')
		)
	);

	const openFlags = $derived(shell.openFlags ?? 0);

	const buttonClass =
		'relative grid size-9 shrink-0 place-items-center rounded-md text-muted outline-none hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus data-[state=open]:bg-surface-hover';
	const activeClass = 'bg-surface-active text-fg hover:bg-surface-active';
</script>

{#snippet link(
	href: string,
	label: string,
	Icon: IconComponent,
	active: boolean,
	shortcut?: string,
	badge?: { count: number; tone: 'danger' | 'accent' | 'neutral' }
)}
	<Tooltip content={label} {shortcut} side="right" sideOffset={8}>
		{#snippet trigger({ props })}
			<a
				{...props}
				{href}
				aria-label={label}
				aria-current={active ? 'page' : undefined}
				class={cn(buttonClass, active && activeClass)}
			>
				<Icon class="size-[18px]" />
				{#if badge && badge.count > 0}
					<span
						class={cn(
							'absolute top-0.5 right-0.5 grid h-3.5 min-w-3.5 place-items-center rounded-full px-0.5 tabular text-[9px] leading-none font-semibold',
							badge.tone === 'danger'
								? 'bg-danger text-danger-fg'
								: badge.tone === 'accent'
									? 'bg-accent text-accent-fg'
									: 'bg-surface-active text-muted'
						)}
						aria-hidden="true"
					>
						{badge.count > 99 ? '99+' : badge.count}
					</span>
				{/if}
			</a>
		{/snippet}
	</Tooltip>
{/snippet}

{#snippet action(label: string, Icon: IconComponent, run: () => void, shortcut?: string)}
	<Tooltip content={label} {shortcut} side="right" sideOffset={8}>
		{#snippet trigger({ props })}
			<button {...props} type="button" aria-label={label} class={buttonClass} onclick={run}>
				<Icon class="size-[18px]" />
			</button>
		{/snippet}
	</Tooltip>
{/snippet}

<nav
	aria-label="Main"
	class="flex h-full w-[52px] shrink-0 flex-col items-center border-r border-border bg-bg pb-2"
>
	<div class="flex h-header shrink-0 items-center">
		<Tooltip content="Expand sidebar" shortcut="[" side="right" sideOffset={8}>
			{#snippet trigger({ props })}
				<button
					{...props}
					type="button"
					aria-label="Expand sidebar"
					class={buttonClass}
					onclick={() => sidebar.toggle()}
				>
					<PanelLeft class="size-[18px] -scale-x-100" />
				</button>
			{/snippet}
		</Tooltip>
	</div>

	<div class="no-scrollbar flex min-h-0 flex-col items-center gap-1 overflow-y-auto pt-1">
		{@render action('Command menu', CommandIcon, () => palette.show(), 'mod+k')}

		{#if competition}
			<span class="my-1 h-px w-6 shrink-0 bg-border" aria-hidden="true"></span>
			{@render link(base, `${competition.name}: Overview`, LayoutDashboard, path === base)}
			{@render link(
				`${base}/challenges`,
				attentionCount > 0
					? `All challenges · ${attentionCount} need${attentionCount === 1 ? 's' : ''} attention`
					: 'All challenges',
				ListTodo,
				path === `${base}/challenges` || path.startsWith('/challenges/'),
				undefined,
				{ count: attentionCount, tone: anyBlocked ? 'danger' : 'neutral' }
			)}
			{#if competition.manual}
				{@render link(`${base}/challenges?new=1`, 'New challenge', Plus, false)}
			{/if}
		{/if}

		<DropdownMenu.Root>
			<Tooltip content="Competitions" shortcut="g c" side="right" sideOffset={8}>
				{#snippet trigger({ props })}
					<DropdownMenu.Trigger
						{...props}
						aria-label="Competitions"
						class={cn(
							buttonClass,
							(path === '/competitions' || path === '/competitions/new') && activeClass
						)}
					>
						<Trophy class="size-[18px]" />
					</DropdownMenu.Trigger>
				{/snippet}
			</Tooltip>
			<DropdownMenu.Content side="right" align="start" sideOffset={8} class="w-64">
				<DropdownMenu.Group>
					<DropdownMenu.GroupHeading>Competitions</DropdownMenu.GroupHeading>
					{#each shell.competitions as c (c.id)}
						<DropdownMenu.Item
							checked={c.id === competition?.id}
							onSelect={() => onSelectCompetition?.(c.id)}
						>
							<span class="truncate">{c.name}</span>
						</DropdownMenu.Item>
					{:else}
						<p class="px-2 py-1.5 text-xs text-faint">No active competitions</p>
					{/each}
				</DropdownMenu.Group>
				<DropdownMenu.Separator />
				<DropdownMenu.Item icon={Trophy} shortcut="g c" onSelect={() => goto('/competitions')}>
					All competitions
				</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Root>

		<span class="my-1 h-px w-6 shrink-0 bg-border" aria-hidden="true"></span>
		{@render link(
			'/flags',
			openFlags > 0 ? `Flags · ${openFlags} waiting for review` : 'Flags',
			FlagTriangleRight,
			path.startsWith('/flags'),
			'g f',
			{ count: openFlags, tone: 'accent' }
		)}
		{@render link('/agents', 'Agents', Bot, path.startsWith('/agents'), 'g a')}
		{@render link('/members', 'Members', Users, path.startsWith('/members'), 'g m')}
		{@render link('/prompts', 'Prompts', NotebookText, path.startsWith('/prompts'), 'g p')}
		{@render link('/settings/general', 'Settings', Settings, path.startsWith('/settings'), 'g s')}
	</div>

	<div class="mt-auto flex shrink-0 flex-col items-center gap-1 pt-2">
		{@render action(
			theme.resolved === 'dark' ? 'Switch to light theme' : 'Switch to dark theme',
			theme.resolved === 'dark' ? Sun : Moon,
			() => (theme.preference = theme.resolved === 'dark' ? 'light' : 'dark')
		)}
		{@render action('Keyboard shortcuts', Keyboard, () => shortcutHelp.show(), '?')}
		<WorkspaceMenu {shell} {canInvite} {onLogout} variant="rail" />
	</div>
</nav>
