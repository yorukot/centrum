<script lang="ts">
	import { Command as CommandIcon, Keyboard, Monitor, Moon, Palette, Sun } from '@lucide/svelte';
	import { theme, type ThemePreference } from '$lib/stores/theme.svelte';
	import CommandPalette from './CommandPalette.svelte';
	import ShortcutHelp from './ShortcutHelp.svelte';
	import { palette, useCommands, type Command } from './commands.svelte';
	import { shortcutHelp } from './help.svelte';
	import { shortcuts, useShortcut } from './shortcuts.svelte';

	/**
	 * Global keyboard layer, mounted once in the root layout: installs the keydown
	 * listener, the ⌘K palette, the `?` help dialog and app-wide commands.
	 */

	$effect(() => shortcuts.install());

	useShortcut({
		id: 'global:palette',
		keys: 'mod+k',
		description: 'Open command palette',
		group: 'General',
		scope: '*',
		allowInInput: true,
		handler: () => palette.toggle()
	});

	useShortcut({
		id: 'global:help',
		keys: '?',
		description: 'Show keyboard shortcuts',
		group: 'General',
		handler: () => shortcutHelp.toggle()
	});

	const themeOptions: { value: ThemePreference; label: string; icon: typeof Sun }[] = [
		{ value: 'light', label: 'Light', icon: Sun },
		{ value: 'dark', label: 'Dark', icon: Moon },
		{ value: 'system', label: 'System', icon: Monitor }
	];

	useCommands(() => [
		{
			id: 'preferences.theme',
			label: 'Change theme…',
			group: 'Preferences',
			icon: Palette,
			keywords: ['appearance', 'dark mode', 'light mode', 'colour'],
			priority: -20,
			placeholder: 'Choose a theme…',
			children: (): Command[] =>
				themeOptions.map((option) => ({
					id: `preferences.theme.${option.value}`,
					label: option.label,
					icon: option.icon,
					group: 'Theme',
					hint: theme.preference === option.value ? 'Current' : undefined,
					run: () => {
						theme.preference = option.value;
					}
				}))
		},
		{
			id: 'preferences.theme.toggle',
			label: 'Toggle dark mode',
			group: 'Preferences',
			icon: Moon,
			priority: -20,
			run: () => {
				theme.preference = theme.resolved === 'dark' ? 'light' : 'dark';
			}
		},
		{
			id: 'help.shortcuts',
			label: 'Keyboard shortcuts',
			group: 'Help',
			icon: Keyboard,
			shortcut: '?',
			bindShortcut: false,
			priority: -30,
			run: () => shortcutHelp.show()
		},
		{
			id: 'help.design',
			label: 'Open design system',
			group: 'Help',
			icon: CommandIcon,
			keywords: ['components', 'tokens', 'ui kit'],
			priority: -30,
			href: '/design'
		}
	]);
</script>

<CommandPalette />
<ShortcutHelp />
