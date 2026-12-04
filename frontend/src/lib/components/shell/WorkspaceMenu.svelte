<script lang="ts">
	import { goto } from '$app/navigation';
	import {
		ChevronsUpDown,
		Keyboard,
		LogOut,
		Monitor,
		Moon,
		Palette,
		Settings,
		Sun,
		UserPlus,
		Users
	} from '@lucide/svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { shortcutHelp } from '$lib/keyboard/help.svelte';
	import { theme, type ThemePreference } from '$lib/stores/theme.svelte';
	import type { ShellData } from './types';

	/**
	 * Workspace and account block pinned to the bottom of the sidebar: your avatar, the
	 * workspace name and your name. Opens the account menu (settings, invite, shortcuts,
	 * theme, log out). There is one workspace per installation, so there is nothing to switch.
	 */
	interface Props {
		shell: ShellData;
		/** Only owners and admins can invite; others get a link to the member list. */
		canInvite?: boolean;
		/** Called when the user picks "Log out" (POST /auth/logout). */
		onLogout?: () => void;
		/** `block`: avatar, workspace and name (expanded sidebar). `rail`: avatar only. */
		variant?: 'block' | 'rail';
	}

	let { shell, canInvite = false, onLogout, variant = 'block' }: Props = $props();

	const themes: { value: ThemePreference; label: string; icon: typeof Sun }[] = [
		{ value: 'light', label: 'Light', icon: Sun },
		{ value: 'dark', label: 'Dark', icon: Moon },
		{ value: 'system', label: 'System', icon: Monitor }
	];
</script>

<DropdownMenu.Root>
	{#if variant === 'rail'}
		<Tooltip content="{shell.workspace.name} · {shell.user.name || shell.user.email}" side="right">
			{#snippet trigger({ props })}
				<DropdownMenu.Trigger
					{...props}
					class="grid size-9 shrink-0 place-items-center rounded-md outline-none hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus data-[state=open]:bg-surface-hover"
					aria-label="Account menu"
				>
					<Avatar
						name={shell.user.name || shell.user.email}
						src={shell.user.avatarUrl}
						colorKey={shell.user.id}
						size="md"
					/>
				</DropdownMenu.Trigger>
			{/snippet}
		</Tooltip>
	{:else}
		<DropdownMenu.Trigger
			class="flex h-11 w-full min-w-0 items-center gap-2.5 rounded-md px-2 text-left outline-none hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus data-[state=open]:bg-surface-hover"
			aria-label="Account menu"
		>
			<Avatar
				name={shell.user.name || shell.user.email}
				src={shell.user.avatarUrl}
				colorKey={shell.user.id}
				size="lg"
				class="shrink-0"
			/>
			<span class="flex min-w-0 flex-1 flex-col leading-tight">
				<span class="truncate text-sm font-medium text-fg">{shell.workspace.name}</span>
				<span class="truncate text-xs text-muted">{shell.user.name || shell.user.email}</span>
			</span>
			<ChevronsUpDown class="size-3.5 shrink-0 text-faint" />
		</DropdownMenu.Trigger>
	{/if}
	<DropdownMenu.Content
		side={variant === 'rail' ? 'right' : 'top'}
		align={variant === 'rail' ? 'end' : 'start'}
		class="w-60"
		sideOffset={6}
	>
		<div class="flex min-w-0 flex-col px-2 pt-1.5 pb-2">
			{#if shell.user.name}
				<span class="truncate text-sm font-medium text-fg">{shell.user.name}</span>
			{/if}
			<span class="truncate text-xs text-muted">{shell.user.email}</span>
		</div>
		<DropdownMenu.Separator />
		<DropdownMenu.Item icon={Settings} shortcut="g s" onSelect={() => goto('/settings/general')}>
			Settings
		</DropdownMenu.Item>
		{#if canInvite}
			<DropdownMenu.Item icon={UserPlus} onSelect={() => goto('/members?invite=1')}>
				Invite members
			</DropdownMenu.Item>
		{:else}
			<DropdownMenu.Item icon={Users} shortcut="g m" onSelect={() => goto('/members')}>
				Members
			</DropdownMenu.Item>
		{/if}
		<DropdownMenu.Item icon={Keyboard} shortcut="?" onSelect={() => shortcutHelp.show()}>
			Keyboard shortcuts
		</DropdownMenu.Item>
		<DropdownMenu.Sub>
			<DropdownMenu.SubTrigger
				icon={Palette}
				hint={themes.find((t) => t.value === theme.preference)?.label}
			>
				Theme
			</DropdownMenu.SubTrigger>
			<DropdownMenu.SubContent class="min-w-40">
				<DropdownMenu.RadioGroup
					value={theme.preference}
					onValueChange={(v) => (theme.preference = v as ThemePreference)}
				>
					{#each themes as option (option.value)}
						<DropdownMenu.RadioItem value={option.value} icon={option.icon}>
							{option.label}
						</DropdownMenu.RadioItem>
					{/each}
				</DropdownMenu.RadioGroup>
			</DropdownMenu.SubContent>
		</DropdownMenu.Sub>
		<DropdownMenu.Separator />
		<DropdownMenu.Item icon={LogOut} onSelect={() => (onLogout ? onLogout() : goto('/login'))}>
			Log out
		</DropdownMenu.Item>
	</DropdownMenu.Content>
</DropdownMenu.Root>
