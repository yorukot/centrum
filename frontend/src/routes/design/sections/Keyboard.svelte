<script lang="ts">
	import { Command as CommandIcon, Keyboard, Sparkles } from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { palette, useCommands } from '$lib/keyboard/commands.svelte';
	import { shortcutHelp } from '$lib/keyboard/help.svelte';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	// Registered while /design is mounted: shows up in ⌘K and in the ? dialog.
	useCommands([
		{
			id: 'design.demo-command',
			label: 'Say hello from the design system',
			group: 'Design system',
			icon: Sparkles,
			keywords: ['demo', 'example'],
			shortcut: 'shift+h',
			run: () => toast.info('Hello from a registered command')
		}
	]);

	const rows: [string, string][] = [
		['mod+k', 'Open the command menu'],
		['?', 'Show keyboard shortcuts'],
		['/', 'Focus the list filter'],
		['g c', 'Go to competitions (also g a, g m, g s)'],
		['[', 'Toggle sidebar'],
		['j', 'Next row (k previous, arrows too)'],
		['x', 'Select row (shift+x for a range)'],
		['enter', 'Open focused row'],
		['esc', 'Clear selection, close overlays']
	];
</script>

<Section
	id="keyboard"
	title="Keyboard"
	description="A scoped shortcut registry with g-chords, plus a command palette whose entries are registered by any component. This section registers a demo command (shift+h)."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="Global shortcuts" flush>
			<div class="flex flex-col divide-y divide-border">
				{#each rows as [keys, label] (keys)}
					<div class="flex h-9 items-center gap-3 px-4 text-sm">
						<span class="flex-1 text-muted">{label}</span>
						<Kbd {keys} />
					</div>
				{/each}
			</div>
		</Specimen>
		<Specimen
			label="Palette & help"
			code={'useCommands([{ id, label, group, icon, shortcut, run }])'}
			class="flex-col items-start"
		>
			<p class="text-sm text-muted">
				Commands carry an icon, keywords and an optional shortcut. A command with a
				<code class="font-mono text-xs text-fg">shortcut</code> is also bound globally while registered.
			</p>
			<div class="flex gap-2">
				<Button size="sm" icon={CommandIcon} shortcut="mod+k" onclick={() => palette.show()}>
					Command menu
				</Button>
				<Button
					size="sm"
					variant="ghost"
					icon={Keyboard}
					shortcut="?"
					onclick={() => shortcutHelp.show()}
				>
					Shortcuts
				</Button>
			</div>
		</Specimen>
	</div>
</Section>
