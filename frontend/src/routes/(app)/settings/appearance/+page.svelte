<script lang="ts">
	import { RadioGroup } from 'bits-ui';
	import { Check, Keyboard } from '@lucide/svelte';
	import SettingsPage from '$lib/components/shell/SettingsPage.svelte';
	import SettingsRow from '$lib/components/shell/SettingsRow.svelte';
	import SettingsSection from '$lib/components/shell/SettingsSection.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import { shortcutHelp } from '$lib/keyboard/help.svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import { theme, type ThemePreference } from '$lib/stores/theme.svelte';
	import { cn } from '$lib/utils';
	import ThemePreview from './ThemePreview.svelte';

	const options: { value: ThemePreference; label: string; description: string }[] = [
		{ value: 'light', label: 'Light', description: 'Always light' },
		{ value: 'dark', label: 'Dark', description: 'Always dark' },
		{ value: 'system', label: 'System', description: 'Match your OS' }
	];
</script>

<SettingsPage
	title="Appearance"
	description="How Centrum looks on this device. Saved in this browser."
>
	<SettingsSection title="Theme" description="Choose light, dark, or match your operating system.">
		<RadioGroup.Root
			bind:value={() => theme.preference, (v) => (theme.preference = v as ThemePreference)}
			aria-label="Theme"
			class="grid grid-cols-3 gap-3 p-4"
		>
			{#each options as option (option.value)}
				<RadioGroup.Item
					value={option.value}
					class="group flex flex-col gap-2 rounded-lg text-left outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
				>
					{#snippet children({ checked })}
						<div
							class={cn(
								'relative aspect-[16/10] overflow-hidden rounded-md border transition-shadow duration-100',
								checked
									? 'border-accent shadow-[0_0_0_1px_var(--accent)]'
									: 'border-border group-hover:border-border-strong'
							)}
						>
							{#if option.value === 'system'}
								<div class="absolute inset-0 [clip-path:polygon(0_0,100%_0,0_100%)]">
									<ThemePreview theme="light" />
								</div>
								<div class="absolute inset-0 [clip-path:polygon(100%_0,100%_100%,0_100%)]">
									<ThemePreview theme="dark" />
								</div>
							{:else}
								<ThemePreview theme={option.value} />
							{/if}
						</div>
						<div class="flex items-center gap-2 px-0.5">
							<span
								class={cn(
									'grid size-3.5 place-items-center rounded-full border',
									checked ? 'border-accent bg-accent text-accent-fg' : 'border-border-strong'
								)}
							>
								{#if checked}<Check class="size-2.5" strokeWidth={3.5} />{/if}
							</span>
							<span class="text-sm font-medium text-fg">{option.label}</span>
							<span class="truncate text-xs text-muted">{option.description}</span>
						</div>
					{/snippet}
				</RadioGroup.Item>
			{/each}
		</RadioGroup.Root>
	</SettingsSection>

	<SettingsSection title="Interface">
		<SettingsRow
			label="Expanded sidebar"
			description="Off shows a slim icon rail. Toggle anytime with [ or from the command menu."
			for="appearance-sidebar"
		>
			<Switch
				id="appearance-sidebar"
				bind:checked={() => !sidebar.collapsed, (v) => (sidebar.collapsed = !v)}
			/>
		</SettingsRow>
		<SettingsRow
			label="Keyboard shortcuts"
			description="Centrum is keyboard-first. Press ? anywhere."
		>
			<Button size="sm" icon={Keyboard} onclick={() => shortcutHelp.show()}>View shortcuts</Button>
		</SettingsRow>
	</SettingsSection>
</SettingsPage>
